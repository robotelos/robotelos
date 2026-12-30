// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package postgres implements the conversation protocol's store.Store on
// PostgreSQL. A command is one transaction on one conversation: it locks the
// conversation row, appends events with the next contiguous sequence numbers,
// saves its receipt and commits. The schema is db/migrations (migration 20261113120100 and later).
//
// Tenants are separated twice. First the scope in the context (store.WithAccount,
// store.AsSystem): an operation on an existing conversation from another account
// than its home account fails with store.ErrNotFound, like a missing one, and one
// without a scope fails with store.ErrNoAccount (store.Reach). Then row level
// security: every transaction sets the transaction-local setting
// robotelos.account_id to the conversation's home account, which for an account
// scope is the caller's own, and the policies of migration 20261113120200 filter
// every table on it. The application
// connects as a role that is neither the table owner nor allowed to bypass the
// policies; the agent-turn queue is claimed through a second pool whose role may
// work across accounts but can reach nothing except the queue.
package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/protocol/telemetry"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/pglock"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// Store is a PostgreSQL-backed store.Store.
type Store struct {
	db       *sql.DB // the application pool: tenant-scoped work
	workerDB *sql.DB // the worker pool: claims queued turns across accounts

	poll                time.Duration
	pollSet             bool
	lockTimeout         time.Duration
	listenURL           string
	lis                 *Listener // the listening connection; nil without notifications
	releaseTurnInterest func()
	ownLis              bool   // the store made it and closes it
	prefix              string // the notification channel names start with this
	shards              int    // commit channels the conversations are spread over

	metrics        *telemetry.Metrics
	tracer         trace.Tracer
	meterProvider  metric.MeterProvider
	tracerProvider trace.TracerProvider
	unregister     func() error

	// beforeOp, when set, runs in observe before an operation and may refuse it. It is nil in a
	// release build: only the option of a devtools build sets it.
	beforeOp func(ctx context.Context, op string) error

	homes sync.Map // conversation id -> homeInfo (it never changes)

	defaultClass string // retention class of a new conversation whose account has no policy

	mu       sync.Mutex
	wake     map[string]*waiter // conversation id -> closed when it gets new events
	turnWake chan struct{}      // closed when turns may have been queued

	outMu        sync.Mutex
	outbox       map[string]uint64   // conversation -> newest head
	outReconcile map[uint32]struct{} // shards needing a journal read after overflow
	outTurn      bool                // a turn was queued
	cancel       context.CancelFunc
	bg           sync.WaitGroup
	closeDB      bool
}

var (
	_ store.Store    = (*Store)(nil)
	_ store.Interest = (*Store)(nil)
)

// Option configures a Store.
type Option func(*Store)

// WithLockTimeout bounds how long a transaction waits for the conversation lock
// (or the create lock). A stuck holder then fails the waiter with a lock_timeout
// error, which a client can retry, instead of blocking it indefinitely. Zero
// disables the bound. Default 10 s.
func WithLockTimeout(d time.Duration) Option { return func(s *Store) { s.lockTimeout = d } }

// WithPollInterval sets how often Wait looks at the database. A commit in this
// process wakes waiters at once, and with WithNotify a commit in another process
// does too; the poll is the safety net. Default 100 ms, or 2 s with WithNotify.
func WithPollInterval(d time.Duration) Option {
	return func(s *Store) { s.poll, s.pollSet = d, true }
}

// WithWorkerDB sets the pool used to claim turns. Its role must be allowed to
// work across accounts (robotelos_worker). Without it the application pool is used,
// which only works if that role bypasses row level security (a test superuser).
func WithWorkerDB(db *sql.DB) Option { return func(s *Store) { s.workerDB = db } }

// WithDefaultRetentionClass sets the retention class given to a new conversation
// whose account has no row in robotelos_account_retention. The class must exist in
// robotelos_retention_classes. Default "content-1y".
func WithDefaultRetentionClass(class string) Option {
	return func(s *Store) { s.defaultClass = class }
}

// WithNotify turns on cross-process wake-ups: a dedicated connection to
// listenURL runs LISTEN, and commits send NOTIFY after they commit, coalesced
// into batches. A lost notification costs latency only, because every waiter
// also polls. The listener reconnects with backoff and wakes everything when it
// has to.
func WithNotify(listenURL string) Option { return func(s *Store) { s.listenURL = listenURL } }

// WithListener shares a listening connection with other users, such as a Bus, so that the
// process holds one. The caller closes it. It replaces WithNotify's own connection.
func WithListener(l *Listener) Option { return func(s *Store) { s.lis = l } }

// WithCommitShards changes how many channels commits are announced on. Values
// below 1 or above 1,024 select the nearest supported bound.
func WithCommitShards(n int) Option {
	return func(s *Store) { s.shards = min(max(n, 1), maxCommitShards) }
}

// WithNotifyPrefix changes the prefix of the notification channels. Channels are shared by the
// whole database, so tests that share a database give each store its own.
func WithNotifyPrefix(p string) Option { return func(s *Store) { s.prefix = p } }

// WithTelemetry sends the store's metrics and spans to the given providers; nil
// selects the global OpenTelemetry providers.
func WithTelemetry(mp metric.MeterProvider, tp trace.TracerProvider) Option {
	return func(s *Store) { s.meterProvider, s.tracerProvider = mp, tp }
}

// New returns a Store on an open database. The caller owns db and its pool size.
func New(db *sql.DB, opts ...Option) *Store {
	s := &Store{
		db: db, poll: 100 * time.Millisecond, lockTimeout: 10 * time.Second, defaultClass: "content-1y",
		wake: map[string]*waiter{}, turnWake: make(chan struct{}),
		outbox: map[string]uint64{}, outReconcile: map[uint32]struct{}{},
		prefix: "robotelos", shards: DefaultCommitShards,
	}
	for _, o := range opts {
		o(s)
	}
	if s.workerDB == nil {
		s.workerDB = db
	}
	s.metrics, _ = telemetry.New(s.meterProvider)
	s.tracer = telemetry.Tracer(s.tracerProvider)
	s.observePools()
	if s.lis == nil && s.listenURL != "" {
		s.lis, s.ownLis = NewListener(s.listenURL), true
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	if s.lis != nil {
		s.lis.Handle(s.onNotify)
		s.lis.OnConnect(s.signalAll)                         // anything committed while the connection was not listening
		s.releaseTurnInterest, _ = s.lis.hold(ctx, s.prefix) // turns: held for the life of the store
		s.bg.Add(1)
		go s.notifyLoop(ctx)
	}
	return s
}

// Open connects with the pgx driver and returns a Store that closes the pool on Close.
func Open(ctx context.Context, databaseURL string, opts ...Option) (*Store, error) {
	db := obs.OpenSQL(databaseURL, obs.Providers{})
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping PostgreSQL: %w", err)
	}
	s := New(db, opts...)
	s.closeDB = true
	return s, nil
}

// Close stops the background goroutines and, for a Store made by Open, closes the pool.
func (s *Store) Close() error {
	s.cancel()
	s.bg.Wait()
	if s.releaseTurnInterest != nil {
		s.releaseTurnInterest()
	}
	if s.ownLis {
		s.lis.Close()
	}
	if s.unregister != nil {
		_ = s.unregister()
	}
	if s.closeDB {
		return s.db.Close()
	}
	return nil
}

// ---- wake-ups ---------------------------------------------------------------

// waiter is what the waiters of one conversation share: a channel that closes when the conversation
// has news, and the head that the news carried, when it came with a notification.
type waiter struct {
	ch   chan struct{}
	head uint64 // written before ch is closed
	refs int    // protected by Store.mu
}

func (s *Store) waiterFor(id string) *waiter {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.wake[id]
	if !ok {
		w = &waiter{ch: make(chan struct{})}
		s.wake[id] = w
	}
	w.refs++
	return w
}

func (s *Store) releaseWaiter(id string, w *waiter) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.refs--
	if w.refs == 0 && s.wake[id] == w {
		delete(s.wake, id)
	}
}

// signal wakes the waiters of the conversation. head is the head the commit reached, or 0 when it
// is not known (a reconnect, which only says that something may have changed).
func (s *Store) signal(id string, head uint64) {
	s.mu.Lock()
	if w, ok := s.wake[id]; ok {
		w.head = head
		close(w.ch)
		delete(s.wake, id)
	}
	s.mu.Unlock()
}

func (s *Store) signalTurns() {
	s.mu.Lock()
	close(s.turnWake)
	s.turnWake = make(chan struct{})
	s.mu.Unlock()
}

// signalAll wakes every waiter, so that each re-reads the database. It is what
// a reconnected listener does, because it may have missed notifications.
func (s *Store) signalAll() {
	s.mu.Lock()
	for id, w := range s.wake {
		close(w.ch)
		delete(s.wake, id)
	}
	close(s.turnWake)
	s.turnWake = make(chan struct{})
	s.mu.Unlock()
}

// TurnWake implements store.Store.
func (s *Store) TurnWake() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.turnWake
}

// healthyPoll is how often a waiter looks without being told while the listening connection is up: a
// notification is lost only when the sender dies between a commit and its flush, and a reconnect wakes
// every waiter by itself. Without the connection the store polls at unhealthyPoll.
const (
	healthyPoll   = 30 * time.Second
	unhealthyPoll = 2 * time.Second
)

// pollNow is the interval a waiter polls at now.
func (s *Store) pollNow(channel string) time.Duration {
	if s.lis == nil || s.pollSet {
		return s.poll
	}
	if s.lis.listening(channel) {
		return healthyPoll
	}
	return unhealthyPoll
}

// DefaultCommitShards is how many channels the commits of the conversations are announced on.
const DefaultCommitShards = 64

// Bound the amount of outstanding reconciliation state for all configurations.
const maxCommitShards = 1024

func (s *Store) commitShard(conversationID string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(conversationID))
	return h.Sum32() % uint32(s.shards)
}

// commitChannel is the channel a commit of the conversation is announced on: <prefix>_c_<shard>.
// A process listens to a channel only while it waits for a conversation on it.
func (s *Store) commitChannel(conversationID string) string {
	return s.commitShardChannel(s.commitShard(conversationID))
}

func (s *Store) commitShardChannel(shard uint32) string {
	return fmt.Sprintf("%s_c_%d", s.prefix, shard)
}

// commitPayload is what a commit notification says: the conversation and the head it reached.
func commitPayload(conversationID string, head uint64) string {
	return conversationID + ":" + strconv.FormatUint(head, 10)
}

func parseCommitPayload(p string) (string, uint64, bool) {
	i := strings.LastIndexByte(p, ':')
	if i <= 0 {
		return "", 0, false
	}
	head, err := strconv.ParseUint(p[i+1:], 10, 64)
	if err != nil {
		return "", 0, false
	}
	return p[:i], head, true
}

// queueCommit announces a commit with the next NOTIFY batch. Sending happens after the commit and
// is best effort: a lost notification is covered by the poll. Commits of one conversation within
// a batch are one notification with the newest head.
func (s *Store) queueCommit(id string, head uint64) {
	if s.lis == nil {
		return
	}
	s.outMu.Lock()
	coalesced := s.enqueueCommitHint(id, head)
	s.outMu.Unlock()
	if coalesced {
		s.metrics.Count(context.Background(), s.metrics.CommitHintsCoalesced, 1)
	}
}

func (s *Store) queueTurn() {
	if s.lis == nil {
		return
	}
	s.outMu.Lock()
	s.outTurn = true
	s.outMu.Unlock()
}

// Watch implements store.Interest: the process listens to the commit channel of the conversation's
// shard until release is called. A process that does not watch a conversation, or any on its shard,
// is not woken by its commits.
func (s *Store) Watch(ctx context.Context, conversationID string) (func(), error) {
	if s.lis == nil {
		return func() {}, nil
	}
	channel := s.commitChannel(conversationID)
	release, err := s.lis.hold(ctx, channel)
	if err == nil {
		err = s.lis.await(ctx, channel, true)
	}
	if errors.Is(err, errListenerClosed) {
		release()
		return func() {}, nil
	}
	if err != nil {
		release()
	}
	return release, err
}

const (
	maxQueuedCommitHints = 1024
	maxCommitHintBatch   = 128
	reconcilePayload     = "r"
	initialNotifyRetry   = 250 * time.Millisecond
	maxNotifyRetry       = 2 * time.Second
)

func nextCommitHintRetry(current time.Duration) time.Duration {
	if current <= 0 {
		return initialNotifyRetry
	}
	if current >= maxNotifyRetry/2 {
		return maxNotifyRetry
	}
	return current * 2
}

// enqueueCommitHint is called under outMu. Existing heads remain coalesced by
// conversation. An unadmitted exact hint becomes one journal recheck per shard.
func (s *Store) enqueueCommitHint(id string, head uint64) bool {
	if previous, ok := s.outbox[id]; ok {
		s.outbox[id] = max(previous, head)
		return false
	}
	// A uint64 head takes at most 20 decimal bytes, plus its separator.
	if len(s.outbox) >= maxQueuedCommitHints || len(id) > maxNotifyPayload-21 {
		s.outReconcile[s.commitShard(id)] = struct{}{}
		return true
	}
	s.outbox[id] = head
	return false
}

type commitHint struct {
	id   string
	head uint64
}

type commitHintBatch struct {
	hints     []commitHint
	reconcile []uint32
	turn      bool
}

func (b commitHintBatch) len() int {
	n := len(b.hints) + len(b.reconcile)
	if b.turn {
		n++
	}
	return n
}

func (s *Store) takeCommitHints() commitHintBatch {
	s.outMu.Lock()
	defer s.outMu.Unlock()
	batch := commitHintBatch{turn: s.outTurn}
	s.outTurn = false
	// A continuing stream of shard hints still leaves room for exact heads.
	for shard := range s.outReconcile {
		if len(batch.reconcile) == maxCommitHintBatch/2 {
			break
		}
		batch.reconcile = append(batch.reconcile, shard)
		delete(s.outReconcile, shard)
	}
	for id, head := range s.outbox {
		if batch.len() == maxCommitHintBatch {
			break
		}
		batch.hints = append(batch.hints, commitHint{id: id, head: head})
		delete(s.outbox, id)
	}
	return batch
}

// notifyLoop sends bounded SQL statements outside the producer lock.
func (s *Store) notifyLoop(ctx context.Context) {
	defer s.bg.Done()
	t := time.NewTicker(10 * time.Millisecond)
	defer t.Stop()
	var retryDelay time.Duration
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		batch := s.takeCommitHints()
		if batch.len() == 0 {
			continue
		}
		if err := s.sendCommitHints(ctx, batch); err != nil {
			if ctx.Err() != nil {
				return
			}
			s.requeue(batch)
			retryDelay = nextCommitHintRetry(retryDelay)
			timer := time.NewTimer(retryDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			continue
		}
		retryDelay = 0
	}
}

func (s *Store) sendCommitHints(ctx context.Context, batch commitHintBatch) error {
	channels := make([]string, 0, batch.len())
	payloads := make([]string, 0, batch.len())
	for _, hint := range batch.hints {
		channels = append(channels, s.commitChannel(hint.id))
		payloads = append(payloads, commitPayload(hint.id, hint.head))
	}
	for _, shard := range batch.reconcile {
		channels = append(channels, s.commitShardChannel(shard))
		payloads = append(payloads, reconcilePayload)
	}
	if batch.turn {
		channels = append(channels, s.prefix)
		payloads = append(payloads, "t")
	}

	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if _, err := s.db.ExecContext(cctx,
		`SELECT pg_notify(t.c, t.p) FROM unnest($1::text[], $2::text[]) AS t(c, p)`,
		pgArray(channels), pgArray(payloads)); err != nil {
		return fmt.Errorf("send commit hints: %w", err)
	}
	return nil
}

// signalShard forces only the shard's active waiters to read authoritative heads.
func (s *Store) signalShard(shard uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, w := range s.wake {
		if s.commitShard(id) == shard {
			close(w.ch)
			delete(s.wake, id)
		}
	}
}

// onNotify turns a notification into a wake-up.
func (s *Store) onNotify(channel, payload string) {
	switch {
	case channel == s.prefix && payload == "t":
		s.metrics.Count(context.Background(), s.metrics.ListenWakeups, 1, telemetry.KeySource.String("notify"))
		s.signalTurns()
	case strings.HasPrefix(channel, s.prefix+"_c_"):
		if payload == reconcilePayload {
			shard, err := strconv.ParseUint(strings.TrimPrefix(channel, s.prefix+"_c_"), 10, 32)
			if err == nil && shard < uint64(s.shards) {
				s.metrics.Count(context.Background(), s.metrics.ListenWakeups, 1, telemetry.KeySource.String("reconcile"))
				s.signalShard(uint32(shard))
			}
			return
		}
		id, head, ok := parseCommitPayload(payload)
		if !ok {
			return
		}
		s.metrics.Count(context.Background(), s.metrics.ListenWakeups, 1, telemetry.KeySource.String("notify"))
		s.signal(id, head)
	}
}

// ---- transactions and tenant ------------------------------------------------

func isUniqueViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

// setAccount makes the transaction work for one account. The setting is
// transaction-local, so it ends with the transaction and cannot leak through the pool.
func setAccount(ctx context.Context, tx *sql.Tx, account string) error {
	if account == "" {
		return store.ErrNoAccount
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
		return fmt.Errorf("set account: %w", err)
	}
	return nil
}

// placement says where a conversation's journal rows live: the retention class and
// the month the conversation was created in (ADR 0003, ADR 0004). Both are
// constant for the life of a conversation. Every journal statement names them, so
// PostgreSQL reads one partition instead of all of them.
type placement struct {
	class string
	month string // a date, YYYY-MM-DD
}

// homeInfo is what the store learns from a conversation id before it opens the
// tenant transaction: the account and the placement.
type homeInfo struct {
	account string
	placement
}

// home returns the home account and placement of a conversation.
func (s *Store) home(ctx context.Context, q querier, id string) (homeInfo, error) {
	if v, ok := s.homes.Load(id); ok {
		return v.(homeInfo), nil
	}
	var h homeInfo
	err := q.QueryRowContext(ctx,
		`SELECT account_id, retention_class, partition_month::text FROM robotelos_conversation_homes WHERE conversation_id = $1`, id).
		Scan(&h.account, &h.class, &h.month)
	if errors.Is(err, sql.ErrNoRows) {
		return homeInfo{}, store.ErrNotFound
	}
	if err != nil {
		return homeInfo{}, fmt.Errorf("read home account: %w", err)
	}
	s.homes.Store(id, h)
	return h, nil
}

// begin starts a write transaction with a bounded lock wait.
func (s *Store) begin(ctx context.Context) (*sql.Tx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin: %w", err)
	}
	if s.lockTimeout > 0 {
		// SET LOCAL takes no bind parameters; the value is a number we format.
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("SET LOCAL lock_timeout = '%dms'", s.lockTimeout.Milliseconds())); err != nil {
			_ = tx.Rollback()
			return nil, fmt.Errorf("set lock timeout: %w", err)
		}
	}
	return tx, nil
}

// reach returns the home account and placement of a conversation if the scope in
// ctx may reach it (store.Reach): a context without a scope fails before the
// lookup, and another account than the home account gets store.ErrNotFound, the
// answer for a missing conversation. The comparison follows the homes cache, so
// a cached home is checked too.
func (s *Store) reach(ctx context.Context, q querier, id string) (homeInfo, error) {
	var h homeInfo
	_, err := store.Reach(ctx, func() (string, error) {
		var err error
		h, err = s.home(ctx, q, id)
		return h.account, err
	})
	if err != nil {
		return homeInfo{}, err
	}
	return h, nil
}

// beginIn starts a write transaction for the conversation's home account, if the
// scope in ctx may reach it. The account set for row level security is the home
// account, which for an account scope is the caller's own.
func (s *Store) beginIn(ctx context.Context, id string) (*sql.Tx, homeInfo, error) {
	tx, err := s.begin(ctx)
	if err != nil {
		return nil, homeInfo{}, err
	}
	h, err := s.reach(ctx, tx, id)
	if err == nil {
		err = setAccount(ctx, tx, h.account)
	}
	if err != nil {
		_ = tx.Rollback()
		return nil, homeInfo{}, err
	}
	return tx, h, nil
}

// beginRead starts a consistent read-only snapshot for an account: the
// conversation's home account, if the scope in ctx may reach it, when none is
// given. With an account given the placement is not looked up: the caller reads
// no journal rows.
func (s *Store) beginRead(ctx context.Context, id, account string) (*sql.Tx, homeInfo, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, homeInfo{}, fmt.Errorf("begin: %w", err)
	}
	h := homeInfo{account: account}
	if account == "" {
		h, err = s.reach(ctx, tx, id)
		if err != nil {
			_ = tx.Rollback()
			return nil, homeInfo{}, err
		}
	}
	if err := setAccount(ctx, tx, h.account); err != nil {
		_ = tx.Rollback()
		return nil, homeInfo{}, err
	}
	return tx, h, nil
}

// Wait implements store.Store. It listens to the conversation's commit channel while it waits (a
// feed holds the interest across waits with Watch, so that the listening does not change between
// them), and a notification that carries a head beyond after ends the wait without a read.
func (s *Store) Wait(ctx context.Context, id string, after uint64) error {
	release, err := s.Watch(ctx, id)
	if err != nil {
		return err
	}
	defer release()
	for {
		ready, err := s.waitForJournal(ctx, id, after)
		if err != nil {
			return endOfContext(ctx, err)
		}
		if ready {
			return nil
		}
	}
}

// endOfContext is the end of the context when a read failed because of it, and err otherwise. The driver does not always say so: between two
// statements it reports a broken connection, and the deadline that it sets on the socket can pass a moment before the context notices its own.
func endOfContext(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}
	return err
}

// waitForJournal holds a reference from before the head read through the
// wait. A timer or cancellation releases it even when nothing was signaled.
func (s *Store) waitForJournal(ctx context.Context, id string, after uint64) (bool, error) {
	w := s.waiterFor(id)
	defer s.releaseWaiter(id, w)
	poll := s.pollNow(s.commitChannel(id)) // choose before head read, including while LISTEN applies
	head, err := s.head(ctx, id)
	if err != nil || head > after {
		return head > after, err
	}
	t := time.NewTimer(poll)
	defer t.Stop()
	select {
	case <-w.ch:
		return w.head > after, nil
	case <-t.C:
		s.metrics.Count(ctx, s.metrics.ListenWakeups, 1, telemetry.KeySource.String("poll"))
		return false, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

func (s *Store) head(ctx context.Context, id string) (uint64, error) {
	tx, _, err := s.beginRead(ctx, id, "")
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var head int64
	err = tx.QueryRowContext(ctx, `SELECT head_seq FROM robotelos_conversations WHERE conversation_id = $1`, id).Scan(&head)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, store.ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("read head: %w", err)
	}
	return uint64(head), nil
}

// Receipt implements store.Store. A conversation-scoped receipt is found through
// the conversation's account; a create_conversation receipt needs the account
// in the context (store.WithAccount).
func (s *Store) Receipt(ctx context.Context, key store.ReceiptKey) (store.ReceiptRecord, bool, error) {
	account := ""
	if key.ConversationID == "" {
		if account = store.AccountFrom(ctx); account == "" {
			return store.ReceiptRecord{}, false, store.ErrNoAccount
		}
	}
	tx, h, err := s.beginRead(ctx, key.ConversationID, account)
	if errors.Is(err, store.ErrNotFound) {
		return store.ReceiptRecord{}, false, nil
	}
	if err != nil {
		return store.ReceiptRecord{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	return lookupReceipt(ctx, tx, key, h.account)
}

// View implements store.Store. The reader sees one consistent snapshot.
func (s *Store) View(ctx context.Context, id string, fn func(store.Reader) error) error {
	return s.observe(ctx, "view", func(ctx context.Context) error { return s.view(ctx, id, fn) })
}

func (s *Store) view(ctx context.Context, id string, fn func(store.Reader) error) error {
	tx, h, err := s.beginRead(ctx, id, "")
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var head int64
	var ended bool
	err = tx.QueryRowContext(ctx, `SELECT head_seq, segment_ends_at <= now() FROM robotelos_conversations WHERE conversation_id = $1`, id).Scan(&head, &ended)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read conversation: %w", err)
	}
	r := &rw{ctx: ctx, q: tx, conv: id, account: h.account, place: h.placement, head: uint64(head), segmentEnded: ended}
	if err := fn(r); err != nil {
		return err
	}
	return r.err
}

// Update implements store.Store.
func (s *Store) Update(ctx context.Context, id string, fn func(store.Tx) error) error {
	return s.observe(ctx, "update", func(ctx context.Context) error { return s.update(ctx, id, fn) })
}

func (s *Store) update(ctx context.Context, id string, fn func(store.Tx) error) error {
	tx, h, err := s.beginIn(ctx, id)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // a no-op after Commit
	var head int64
	var ended bool
	// FOR NO KEY UPDATE is the lightest lock that still serializes writers; it
	// does not block the key-share locks that foreign keys take on this row.
	lockStart := time.Now()
	defer func() { s.metrics.Seconds(ctx, s.metrics.StoreLockWait, time.Since(lockStart)) }()
	err = tx.QueryRowContext(ctx, `SELECT head_seq, segment_ends_at <= now() FROM robotelos_conversations WHERE conversation_id = $1 FOR NO KEY UPDATE`, id).Scan(&head, &ended)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lock conversation: %w", err)
	}
	t := &rw{ctx: ctx, q: tx, conv: id, account: h.account, place: h.placement, head: uint64(head), startHead: uint64(head), segmentEnded: ended}
	committed, err := s.finish(ctx, tx, id, t, fn)
	if err != nil {
		return err
	}
	if committed {
		s.afterCommit(id, t)
	}
	return nil
}

// Create implements store.Store.
func (s *Store) Create(ctx context.Context, key store.ReceiptKey, id string, fn func(store.Tx) error) (*store.ReceiptRecord, error) {
	var rec *store.ReceiptRecord
	err := s.observe(ctx, "create", func(ctx context.Context) (e error) {
		rec, e = s.create(ctx, key, id, fn)
		return e
	})
	return rec, err
}

func (s *Store) create(ctx context.Context, key store.ReceiptKey, id string, fn func(store.Tx) error) (*store.ReceiptRecord, error) {
	account := store.AccountFrom(ctx)
	if account == "" {
		return nil, store.ErrNoAccount
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := setAccount(ctx, tx, account); err != nil {
		return nil, err
	}
	// Serialize tries of the same command: the second one waits for the first
	// to commit, then finds its receipt.
	// Retain the pre-migration lock key so old and new binaries still serialize
	// retries during a rolling deployment. The composite receipt primary key
	// scopes visibility and uniqueness by account; this legacy lock can cause
	// brief cross-account contention for the same principal and command ID.
	lock := key.Sender + "\x1f" + key.ConversationID + "\x1f" + key.CommandID
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lock); err != nil {
		return nil, fmt.Errorf("lock command: %w", err)
	}
	if rec, ok, err := lookupReceipt(ctx, tx, key, account); err != nil {
		return nil, err
	} else if ok {
		return &rec, nil
	}
	return nil, s.createIn(ctx, tx, account, id, fn, nil)
}

// CreatePrimary implements store.Primaries.
func (s *Store) CreatePrimary(ctx context.Context, inst store.Instance, id string, fn func(store.Tx) error) (string, bool, error) {
	var (
		primary string
		created bool
	)
	err := s.observe(ctx, "create_primary", func(ctx context.Context) (e error) {
		primary, created, e = s.createPrimary(ctx, inst, "", id, fn)
		return e
	})
	return primary, created, err
}

// ReplacePrimary implements store.Primaries.
func (s *Store) ReplacePrimary(ctx context.Context, inst store.Instance, stale, id string, fn func(store.Tx) error) (string, bool, error) {
	var (
		primary string
		created bool
	)
	err := s.observe(ctx, "replace_primary", func(ctx context.Context) (e error) {
		primary, created, e = s.createPrimary(ctx, inst, stale, id, fn)
		return e
	})
	return primary, created, err
}

// createPrimary returns inst's primary conversation, or creates id as it when there is none, it was purged, or it is stale.
func (s *Store) createPrimary(ctx context.Context, inst store.Instance, stale, id string, fn func(store.Tx) error) (string, bool, error) {
	account := store.AccountFrom(ctx)
	if account == "" {
		return "", false, store.ErrNoAccount
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := setAccount(ctx, tx, account); err != nil {
		return "", false, err
	}
	// Serialize first calls for one instance: the second waits for the first to commit, then finds its row.
	lock := "robotelos.primary\x1f" + account + "\x1f" + inst.Environment + "\x1f" + inst.AgentID + "\x1f" + inst.Principal
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lock); err != nil {
		return "", false, fmt.Errorf("lock assistant: %w", err)
	}
	var primary string
	var alive bool
	err = tx.QueryRowContext(ctx, `
		SELECT i.conversation_id, EXISTS (SELECT 1 FROM robotelos_conversations c WHERE c.conversation_id = i.conversation_id)
		FROM robotelos_assistant_instances i
		WHERE i.account_id = $1 AND i.environment = $2 AND i.agent_id = $3 AND i.principal = $4`,
		account, inst.Environment, inst.AgentID, inst.Principal).Scan(&primary, &alive)
	switch {
	case err == nil && alive && (stale == "" || primary != stale):
		return primary, false, nil
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return "", false, fmt.Errorf("read assistant: %w", err)
	}
	// None yet, its conversation was purged, or it is stale: this call makes the primary.
	record := func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO robotelos_assistant_instances (account_id, environment, agent_id, principal, conversation_id) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (account_id, environment, agent_id, principal) DO UPDATE SET conversation_id = EXCLUDED.conversation_id, created_at = now()`,
			account, inst.Environment, inst.AgentID, inst.Principal, id)
		if err != nil {
			return fmt.Errorf("record assistant: %w", err)
		}
		return nil
	}
	if err := s.createIn(ctx, tx, account, id, fn, record); err != nil {
		return "", false, err
	}
	return id, true, nil
}

// createIn creates conversation id in account inside tx, runs fn on it and commits; before, runs extra in the same transaction.
func (s *Store) createIn(ctx context.Context, tx *sql.Tx, account, id string, fn func(store.Tx) error, extra func(context.Context, *sql.Tx) error) error {
	// The account's policy picks the retention class, else the store's default. The
	// month comes from the column default, so the database clock decides.
	var pl placement
	err := tx.QueryRowContext(ctx, `
		INSERT INTO robotelos_conversations (conversation_id, account_id, retention_class, segment_ends_at)
		SELECT $1, $2, c.retention_class, now() + make_interval(months => c.segment_cap_months)
		FROM robotelos_retention_classes c
		WHERE c.retention_class = COALESCE((SELECT p.retention_class FROM robotelos_account_retention p WHERE p.account_id = $2), $3)
		RETURNING retention_class, partition_month::text`, id, account, s.defaultClass).Scan(&pl.class, &pl.month)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("postgres: retention class for account %q is not defined in robotelos_retention_classes", account)
	}
	if err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("postgres: conversation %q already exists", id)
		}
		return fmt.Errorf("create conversation: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO robotelos_conversation_homes (conversation_id, account_id, retention_class, partition_month) VALUES ($1, $2, $3, $4::date)`,
		id, account, pl.class, pl.month); err != nil {
		return fmt.Errorf("register home account: %w", err)
	}
	if extra != nil {
		if err := extra(ctx, tx); err != nil {
			return err
		}
	}
	t := &rw{ctx: ctx, q: tx, conv: id, account: account, place: pl}
	if _, err := s.finish(ctx, tx, id, t, fn); err != nil {
		return err
	}
	s.homes.Store(id, homeInfo{account: account, placement: pl})
	s.afterCommit(id, t)
	return nil
}

// afterCommit wakes waiters after a commit, here and in other processes.
func (s *Store) afterCommit(id string, t *rw) {
	s.signal(id, t.head)
	s.queueCommit(id, t.head)
	if t.queuedTurns {
		s.signalTurns()
		s.queueTurn()
	}
}

// finish runs fn, saves the staged receipts and the new head, and commits. It
// reports whether it committed: a transaction that changed nothing (a command
// that was rejected, say) is rolled back instead, which spares the database a
// commit, an advancing transaction id and WAL for no effect.
func (s *Store) finish(ctx context.Context, tx *sql.Tx, id string, t *rw, fn func(store.Tx) error) (bool, error) {
	if err := fn(t); err != nil {
		return false, err
	}
	if t.err != nil {
		return false, t.err
	}
	if !t.wrote && len(t.receipts) == 0 && t.head == t.startHead && t.startHead > 0 {
		return false, nil // the deferred Rollback ends the transaction
	}
	for _, r := range t.receipts {
		raw, err := json.Marshal(r.rec.Receipt)
		if err != nil {
			return false, fmt.Errorf("marshal receipt: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO robotelos_command_receipts (sender, conversation_id, command_id, account_id, payload_digest, receipt) VALUES ($1, $2, $3, $4, $5, $6)`,
			r.key.Sender, r.key.ConversationID, r.key.CommandID, t.account, r.rec.Digest, string(raw)); err != nil {
			return false, fmt.Errorf("save receipt: %w", err)
		}
	}
	if t.head != t.startHead {
		if _, err := tx.ExecContext(ctx, `UPDATE robotelos_conversations SET head_seq = $2, last_event_at = now(), closed_at = NULL, retention_until = NULL WHERE conversation_id = $1`, id, int64(t.head)); err != nil {
			return false, fmt.Errorf("advance head: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	return true, nil
}

// ---- the turn queue ---------------------------------------------------------

// ClaimTurn implements store.Store. It runs as the worker role, across accounts.
// One statement picks the oldest claimable turn with SKIP LOCKED (so concurrent
// claimers never wait for each other and never get the same row) and claims it;
// nothing is written when there is nothing to claim. The database clock decides
// whether a lease has expired.
func (s *Store) ClaimTurn(ctx context.Context, owner string, lease time.Duration) (*store.Turn, error) {
	// A claim that finds nothing is the idle poll, not worth a span; it is still
	// timed.
	started := time.Now()
	t, err := s.claimTurn(ctx, owner, lease)
	result := "ok"
	if err != nil {
		result = "error"
		s.metrics.Count(ctx, s.metrics.StoreErrors, 1, telemetry.KeyReason.String(errorKind(err)))
	}
	s.metrics.Seconds(ctx, s.metrics.StoreDuration, time.Since(started),
		telemetry.KeyOperation.String("claim_turn"), telemetry.KeyOutcome.String(result))
	return t, err
}

func (s *Store) claimTurn(ctx context.Context, owner string, lease time.Duration) (*store.Turn, error) {
	var (
		t        store.Turn
		kind     string
		history  int64
		resume   []byte
		attempts int
	)
	err := s.workerDB.QueryRowContext(ctx, `
		WITH cand AS (
			SELECT conversation_id, turn_id FROM robotelos_agent_turns
			WHERE status = 'ENQUEUED' OR (status = 'CLAIMED' AND lease_until < now())
			ORDER BY created_at, turn_id
			LIMIT 1
			FOR UPDATE SKIP LOCKED)
		UPDATE robotelos_agent_turns t
		SET status = 'CLAIMED', owner = $1, lease_until = now() + make_interval(secs => $2),
		    attempts = t.attempts + 1, updated_at = now()
		FROM cand WHERE t.conversation_id = cand.conversation_id AND t.turn_id = cand.turn_id
		RETURNING t.turn_id, t.account_id, t.conversation_id, t.kind, t.participant_id, t.agent_id, t.trigger_event_id,
		          t.history_up_to, t.resume, t.attempts, t.traceparent, t.run_id, t.created_at`,
		owner, lease.Seconds()).Scan(&t.ID, &t.AccountID, &t.ConversationID, &kind, &t.ParticipantID, &t.AgentID, &t.TriggerEventID, &history, &resume, &attempts, &t.Traceparent, &t.RunID, &t.QueuedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim turn: %w", err)
	}
	t.Kind, t.HistoryUpTo, t.Owner, t.Attempts = store.TurnKind(kind), uint64(history), owner, attempts
	if len(resume) > 0 {
		var rd store.ResumeData
		if err := json.Unmarshal(resume, &rd); err != nil {
			return nil, fmt.Errorf("decode resume data of turn %s: %w", t.ID, err)
		}
		t.Resume = &rd
	}
	return &t, nil
}

// ExtendLease implements store.Store.
func (s *Store) ExtendLease(ctx context.Context, conversationID, turnID, owner string, lease time.Duration) error {
	// A bounded lock wait: a row another session holds fails the extension at the bound
	// (55P03, kind lock_timeout) instead of waiting; the lease is then not extended.
	tx, err := s.workerDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("extend lease: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if s.lockTimeout > 0 {
		if err := pglock.SetLockTimeoutSQL(ctx, tx, s.lockTimeout); err != nil {
			return fmt.Errorf("extend lease: %w", err)
		}
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE robotelos_agent_turns SET lease_until = now() + make_interval(secs => $4), updated_at = now()
		WHERE conversation_id = $1 AND turn_id = $2 AND owner = $3 AND status = 'CLAIMED'`,
		conversationID, turnID, owner, lease.Seconds())
	if err != nil {
		return fmt.Errorf("extend lease: %w", pglock.Classify(err))
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("extend lease: commit: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrLeaseLost
	}
	return nil
}

// ---- reading and writing one conversation -----------------------------------

// querier is what a *sql.DB and a *sql.Tx have in common.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func lookupReceipt(ctx context.Context, q querier, key store.ReceiptKey, account string) (store.ReceiptRecord, bool, error) {
	var digest string
	var raw []byte
	err := q.QueryRowContext(ctx,
		`SELECT payload_digest, receipt FROM robotelos_command_receipts WHERE account_id = $1 AND sender = $2 AND conversation_id = $3 AND command_id = $4`,
		account, key.Sender, key.ConversationID, key.CommandID).Scan(&digest, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ReceiptRecord{}, false, nil
	}
	if err != nil {
		return store.ReceiptRecord{}, false, fmt.Errorf("read receipt: %w", err)
	}
	var rcp protocol.Receipt
	if err := json.Unmarshal(raw, &rcp); err != nil {
		return store.ReceiptRecord{}, false, fmt.Errorf("decode receipt: %w", err)
	}
	return store.ReceiptRecord{Digest: digest, Receipt: rcp}, true, nil
}

type stagedReceipt struct {
	key store.ReceiptKey
	rec store.ReceiptRecord
}

// rw is both the store.Reader and the store.Tx of one conversation. The
// interface methods return no errors, so the first database error is kept in err
// and the methods return zero values after it; Update, Create and View return it.
type rw struct {
	ctx          context.Context
	q            querier
	conv         string
	account      string
	place        placement // where this conversation's journal rows live
	segmentEnded bool      // the conversation reached the end of its segment
	head         uint64
	startHead    uint64
	receipts     []stagedReceipt
	wrote        bool // pending approvals, members or turns were written
	queuedTurns  bool
	err          error
}

var _ store.ReceiptReader = (*rw)(nil)

var (
	_ store.Reader = (*rw)(nil)
	_ store.Tx     = (*rw)(nil)
)

func (r *rw) fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

func (r *rw) Head() uint64 { return r.head }

// SegmentEnded implements store.Reader.
func (r *rw) SegmentEnded() bool { return r.segmentEnded }

func (r *rw) Member(id string) (store.Member, bool) {
	if r.err != nil {
		return store.Member{}, false
	}
	var m store.Member
	err := r.q.QueryRowContext(r.ctx,
		`SELECT kind, role, membership, agent_id, owner FROM robotelos_conversation_members WHERE conversation_id = $1 AND participant_id = $2`,
		r.conv, id).Scan(&m.Kind, &m.Role, &m.Membership, &m.AgentID, &m.Owner)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Member{}, false
	}
	if err != nil {
		r.fail(fmt.Errorf("read member: %w", err))
		return store.Member{}, false
	}
	return m, true
}

func (r *rw) Members() map[string]store.Member {
	out := map[string]store.Member{}
	if r.err != nil {
		return out
	}
	rows, err := r.q.QueryContext(r.ctx,
		`SELECT participant_id, kind, role, membership, agent_id, owner FROM robotelos_conversation_members WHERE conversation_id = $1`, r.conv)
	if err != nil {
		r.fail(fmt.Errorf("read members: %w", err))
		return out
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var m store.Member
		if err := rows.Scan(&id, &m.Kind, &m.Role, &m.Membership, &m.AgentID, &m.Owner); err != nil {
			r.fail(fmt.Errorf("scan member: %w", err))
			return out
		}
		out[id] = m
	}
	r.fail(rows.Err())
	return out
}

func (r *rw) HasEvent(eventID string) bool {
	if r.err != nil {
		return false
	}
	var one int
	err := r.q.QueryRowContext(r.ctx,
		`SELECT 1 FROM robotelos_conversation_events WHERE conversation_id = $1 AND event_id = $2
		 AND retention_class = $3 AND partition_month = $4::date`, r.conv, eventID, r.place.class, r.place.month).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if err != nil {
		r.fail(fmt.Errorf("check event: %w", err))
		return false
	}
	return true
}

const eventColumns = `seq, event, origin, command_id`

func (r *rw) events(query string, args ...any) []store.StoredEvent {
	if r.err != nil {
		return nil
	}
	rows, err := r.q.QueryContext(r.ctx, query, args...)
	if err != nil {
		r.fail(fmt.Errorf("read events: %w", err))
		return nil
	}
	defer func() { _ = rows.Close() }()
	var out []store.StoredEvent
	for rows.Next() {
		var seq int64
		var raw []byte
		var st store.StoredEvent
		if err := rows.Scan(&seq, &raw, &st.Origin, &st.CommandID); err != nil {
			r.fail(fmt.Errorf("scan event: %w", err))
			return nil
		}
		if err := json.Unmarshal(raw, &st.Event); err != nil {
			r.fail(fmt.Errorf("decode event %d: %w", seq, err))
			return nil
		}
		st.Seq = uint64(seq)
		out = append(out, st)
	}
	r.fail(rows.Err())
	return out
}

// Event implements store.Reader. A failed read goes to the transaction's sticky error, as in
// HasEvent, and is never reported as "not found".
func (r *rw) Event(eventID string) (store.StoredEvent, bool) {
	out := r.events(`SELECT `+eventColumns+` FROM robotelos_conversation_events
		WHERE conversation_id = $1 AND event_id = $2 AND retention_class = $3 AND partition_month = $4::date`,
		r.conv, eventID, r.place.class, r.place.month)
	if len(out) == 0 {
		return store.StoredEvent{}, false
	}
	return out[0], true
}

// HeardMarkers implements store.Reader. The event column is json, not jsonb, so the query
// filters by event_type and the relation is matched in Go. No index covers event_type for
// timeline events, so it scans the conversation timeline: the cost grows with the conversation.
func (r *rw) HeardMarkers(messageEventID string) []store.StoredEvent {
	return store.LatestPerSender(r.HeardMarkersOf(messageEventID))
}

// HeardMarkersOf implements store.Reader: the query of HeardMarkers, with the same scope
// (conversation, retention class, partition month), and every marker kept.
func (r *rw) HeardMarkersOf(messageEventID string) []store.StoredEvent {
	rows := r.events(`SELECT `+eventColumns+` FROM robotelos_conversation_events
		WHERE conversation_id = $1 AND event_type = $2 AND retention_class = $3 AND partition_month = $4::date
		ORDER BY seq`, r.conv, protocol.TypeHeard, r.place.class, r.place.month)
	var all []store.StoredEvent
	for _, st := range rows {
		if store.IsHeardMarkerOf(st.Event, messageEventID) {
			all = append(all, st)
		}
	}
	return all
}

// HeardMarkersUpTo implements store.Reader: the query of HeardMarkersOf with a sequence bound and no
// relation filter, so one statement reads the markers of every message. A bound above the largest
// sequence PostgreSQL holds reads every marker.
func (r *rw) HeardMarkersUpTo(upTo uint64) []store.StoredEvent {
	bound := int64(math.MaxInt64)
	if upTo < math.MaxInt64 {
		bound = int64(upTo)
	}
	return r.events(`SELECT `+eventColumns+` FROM robotelos_conversation_events
		WHERE conversation_id = $1 AND event_type = $2 AND seq <= $3 AND retention_class = $4 AND partition_month = $5::date
		ORDER BY seq`, r.conv, protocol.TypeHeard, bound, r.place.class, r.place.month)
}

func (r *rw) Range(after uint64, limit int) []store.StoredEvent {
	if limit <= 0 {
		return nil
	}
	return r.events(`SELECT `+eventColumns+` FROM robotelos_conversation_events WHERE conversation_id = $1 AND seq > $2
		AND retention_class = $4 AND partition_month = $5::date ORDER BY seq LIMIT $3`,
		r.conv, int64(after), limit, r.place.class, r.place.month)
}

func (r *rw) State() []store.StoredEvent {
	out := r.events(`SELECT DISTINCT ON (event_type, state_key) `+eventColumns+` FROM robotelos_conversation_events
		WHERE conversation_id = $1 AND retention_class = $2 AND partition_month = $3::date AND state_key IS NOT NULL
		ORDER BY event_type, state_key, seq DESC`, r.conv, r.place.class, r.place.month)
	slices.SortFunc(out, func(a, b store.StoredEvent) int {
		switch {
		case a.Seq < b.Seq:
			return -1
		case a.Seq > b.Seq:
			return 1
		}
		return 0
	})
	return out
}

func (r *rw) Latest(eventType, stateKey string) (store.StoredEvent, bool) {
	out := r.events(`SELECT `+eventColumns+` FROM robotelos_conversation_events
		WHERE conversation_id = $1 AND event_type = $2 AND state_key = $3
		AND retention_class = $4 AND partition_month = $5::date ORDER BY seq DESC LIMIT 1`,
		r.conv, eventType, stateKey, r.place.class, r.place.month)
	if len(out) == 0 {
		return store.StoredEvent{}, false
	}
	return out[0], true
}

func (r *rw) TimelineTail(n int) ([]store.StoredEvent, uint64) {
	rows := r.events(`SELECT `+eventColumns+` FROM robotelos_conversation_events
		WHERE conversation_id = $1 AND retention_class = $3 AND partition_month = $4::date AND state_key IS NULL
		ORDER BY seq DESC LIMIT $2`, r.conv, n+1, r.place.class, r.place.month)
	older := len(rows) > n
	if older {
		rows = rows[:n]
	}
	slices.Reverse(rows)
	if older && len(rows) > 0 {
		return rows, rows[0].Seq
	}
	return rows, 0
}

func (r *rw) Messages(upTo uint64) []protocol.Event {
	rows := r.events(`SELECT `+eventColumns+` FROM robotelos_conversation_events
		WHERE conversation_id = $1 AND event_type = $2 AND seq <= $3
		AND retention_class = $4 AND partition_month = $5::date ORDER BY seq`,
		r.conv, protocol.TypeMessage, int64(upTo), r.place.class, r.place.month)
	out := make([]protocol.Event, 0, len(rows))
	for _, st := range rows {
		out = append(out, st.Event)
	}
	return out
}

// Append implements store.Tx.
func (r *rw) Append(origin, commandID string, events []protocol.Event) ([]store.StoredEvent, error) {
	if r.err != nil {
		return nil, r.err
	}
	// Check every id first, with no failing statement: a failed statement would
	// abort the PostgreSQL transaction and hide the reason from the caller.
	seen := map[string]struct{}{}
	for _, e := range events {
		if e.EventID == "" {
			return nil, errors.New("postgres: event without event_id")
		}
		if _, dup := seen[e.EventID]; dup || r.HasEvent(e.EventID) {
			return nil, fmt.Errorf("postgres: duplicate event_id %q", e.EventID)
		}
		seen[e.EventID] = struct{}{}
	}
	if r.err != nil {
		return nil, r.err
	}
	out := make([]store.StoredEvent, 0, len(events))
	for _, e := range events {
		raw, err := json.Marshal(e)
		if err != nil {
			return nil, fmt.Errorf("marshal event: %w", err)
		}
		seq := r.head + 1
		var stateKey any
		if e.StateKey != nil {
			stateKey = *e.StateKey
		}
		if _, err := r.q.ExecContext(r.ctx,
			`INSERT INTO robotelos_conversation_events
			   (conversation_id, seq, retention_class, partition_month, account_id, event_id, event_type, state_key, event, origin, command_id)
			 VALUES ($1, $2, $3, $4::date, $5, $6, $7, $8, $9, $10, $11)`,
			r.conv, int64(seq), r.place.class, r.place.month, r.account, e.EventID, e.Type, stateKey, string(raw), origin, commandID); err != nil {
			r.fail(fmt.Errorf("append event: %w", err))
			return nil, r.err
		}
		r.head = seq
		if e.StateKey != nil && e.Type == protocol.TypeParticipant {
			r.applyParticipant(*e.StateKey, e.Content)
		}
		out = append(out, store.StoredEvent{Seq: seq, Event: e, Origin: origin, CommandID: commandID})
	}
	return out, nil
}

func (r *rw) applyParticipant(id string, content json.RawMessage) {
	var pc protocol.ParticipantContent
	if json.Unmarshal(content, &pc) != nil {
		return
	}
	agentID := ""
	if pc.Agent != nil {
		agentID = pc.Agent.AgentID
	}
	if _, err := r.q.ExecContext(r.ctx,
		`INSERT INTO robotelos_conversation_members (conversation_id, participant_id, account_id, kind, role, membership, agent_id, owner)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 ON CONFLICT (conversation_id, participant_id)
		 DO UPDATE SET kind = EXCLUDED.kind, role = EXCLUDED.role, membership = EXCLUDED.membership, agent_id = EXCLUDED.agent_id, owner = EXCLUDED.owner`,
		r.conv, id, r.account, pc.Kind, pc.Role, pc.Membership, agentID, pc.Owner); err != nil {
		r.fail(fmt.Errorf("save member: %w", err))
	}
}

// Receipt implements store.Tx: it sees committed receipts only.
func (r *rw) Receipt(key store.ReceiptKey) (store.ReceiptRecord, bool) {
	if r.err != nil {
		return store.ReceiptRecord{}, false
	}
	rec, ok, err := lookupReceipt(r.ctx, r.q, key, r.account)
	if err != nil {
		r.fail(err)
		return store.ReceiptRecord{}, false
	}
	return rec, ok
}

// PutReceipt implements store.Tx: the receipt is written when the transaction commits.
func (r *rw) PutReceipt(key store.ReceiptKey, rec store.ReceiptRecord) {
	r.receipts = append(r.receipts, stagedReceipt{key, rec})
}

// PutPending implements store.Tx.
func (r *rw) PutPending(p store.PendingApproval) {
	if r.err != nil {
		return
	}
	raw, err := json.Marshal(p)
	if err != nil {
		r.fail(fmt.Errorf("marshal pending approval: %w", err))
		return
	}
	if _, err := r.q.ExecContext(r.ctx,
		`INSERT INTO robotelos_pending_approvals (conversation_id, obligation_id, account_id, pending) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (conversation_id, obligation_id) DO UPDATE SET pending = EXCLUDED.pending`,
		r.conv, p.ObligationID, r.account, string(raw)); err != nil {
		r.fail(fmt.Errorf("save pending approval: %w", err))
		return
	}
	r.wrote = true
}

// TakePending implements store.Tx.
func (r *rw) TakePending(obligationID string) (store.PendingApproval, bool) {
	if r.err != nil {
		return store.PendingApproval{}, false
	}
	var raw []byte
	err := r.q.QueryRowContext(r.ctx,
		`DELETE FROM robotelos_pending_approvals WHERE conversation_id = $1 AND obligation_id = $2 RETURNING pending`,
		r.conv, obligationID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return store.PendingApproval{}, false
	}
	if err != nil {
		r.fail(fmt.Errorf("take pending approval: %w", err))
		return store.PendingApproval{}, false
	}
	var p store.PendingApproval
	if err := json.Unmarshal(raw, &p); err != nil {
		r.fail(fmt.Errorf("decode pending approval: %w", err))
		return store.PendingApproval{}, false
	}
	r.wrote = true
	return p, true
}

// EnqueueTurn implements store.Tx. The row is written in this transaction, so it
// is invisible to claimers until the commit.
func (r *rw) EnqueueTurn(t store.Turn) {
	if r.err != nil {
		return
	}
	var resume any
	if t.Resume != nil {
		raw, err := json.Marshal(t.Resume)
		if err != nil {
			r.fail(fmt.Errorf("marshal resume data: %w", err))
			return
		}
		resume = string(raw)
	}
	res, err := r.q.ExecContext(r.ctx,
		`INSERT INTO robotelos_agent_turns (turn_id, account_id, conversation_id, kind, participant_id, agent_id, trigger_event_id, history_up_to, resume, traceparent, subject, run_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		 ON CONFLICT (conversation_id, trigger_event_id, kind, participant_id) DO NOTHING`,
		t.ID, r.account, r.conv, string(t.Kind), t.ParticipantID, t.AgentID, t.TriggerEventID, int64(t.HistoryUpTo), resume, t.Traceparent, t.Principal, t.RunID)
	if err != nil {
		r.fail(fmt.Errorf("enqueue turn: %w", err))
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		r.wrote, r.queuedTurns = true, true
	}
}

// CompleteTurn implements store.Tx.
func (r *rw) CompleteTurn(turnID, owner string) error {
	if r.err != nil {
		return r.err
	}
	res, err := r.q.ExecContext(r.ctx,
		`UPDATE robotelos_agent_turns SET status = 'DONE', updated_at = now() WHERE conversation_id = $1 AND turn_id = $2 AND owner = $3 AND status = 'CLAIMED'`,
		r.conv, turnID, owner)
	if err != nil {
		r.fail(fmt.Errorf("complete turn: %w", err))
		return r.err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrLeaseLost
	}
	r.wrote = true
	return nil
}

// ReleaseTurn implements store.Store. The attempt that the claim counted is taken back,
// so a claim that never reached the agent does not use up the turn's attempts.
func (s *Store) ReleaseTurn(ctx context.Context, conversationID, turnID, owner string, maxReleases int) error {
	res, err := s.workerDB.ExecContext(ctx, `
		UPDATE robotelos_agent_turns
		SET status = 'ENQUEUED', owner = '', lease_until = NULL, attempts = attempts - 1,
		    releases = releases + 1, updated_at = now()
		WHERE conversation_id = $1 AND turn_id = $2 AND owner = $3 AND status = 'CLAIMED' AND releases < $4`,
		conversationID, turnID, owner, maxReleases)
	if err != nil {
		return fmt.Errorf("release turn: %w", err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	// Nothing was released: either the worker does not hold the claim, or the budget is spent.
	var held int
	err = s.workerDB.QueryRowContext(ctx, `
		SELECT 1 FROM robotelos_agent_turns
		WHERE conversation_id = $1 AND turn_id = $2 AND owner = $3 AND status = 'CLAIMED'`,
		conversationID, turnID, owner).Scan(&held)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrLeaseLost
	}
	if err != nil {
		return fmt.Errorf("release turn: %w", err)
	}
	return store.ErrReleaseBudgetSpent
}

// requeue keeps newer pending heads and degrades excess retries to bounded shard hints.
func (s *Store) requeue(batch commitHintBatch) {
	coalesced := int64(0)
	s.outMu.Lock()
	for _, hint := range batch.hints {
		if s.enqueueCommitHint(hint.id, hint.head) {
			coalesced++
		}
	}
	for _, shard := range batch.reconcile {
		s.outReconcile[shard] = struct{}{}
	}
	s.outTurn = s.outTurn || batch.turn
	s.outMu.Unlock()
	if coalesced > 0 {
		s.metrics.Count(context.Background(), s.metrics.CommitHintsCoalesced, coalesced)
	}
}
