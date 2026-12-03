// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package agent is the worker side of LiveKit's agent dispatch, in Go: a Worker registers
// under an agent name with a LiveKit server (LiveKit Cloud or a self-hosted one), is offered
// jobs (for example a room that needs an agent), accepts or rejects them, and runs the ones
// LiveKit assigns to it. It is the part of LiveKit's Agents framework that Go lacks; it holds
// no audio, speech or model code (docs/architecture/voice-livekit-integration.md, section 5.4).
//
// The behaviour follows the worker of LiveKit's agents-js (Apache-2.0, worker.ts): the same
// connection, registration, heartbeat, status, offer, assignment, termination, drain and
// reconnect rules. Differences are listed on Options and Worker. The wire protocol is
// livekit/protocol's WorkerMessage and ServerMessage over a WebSocket at <url>/agent.
package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"google.golang.org/protobuf/proto"
)

// AttributeAgentName is the participant attribute that carries the agent name; consumers such
// as `lk agent simulate` find the agent participant by it.
const AttributeAgentName = "lk.agent.name"

const (
	maxQueuedMessages = 128
	readLimit         = 4 << 20 // job metadata may be up to 512 KiB
)

// Permissions are the participant permissions of every agent this worker starts.
type Permissions struct {
	CanPublish        bool
	CanSubscribe      bool
	CanPublishData    bool
	CanUpdateMetadata bool
	Hidden            bool
}

// DefaultPermissions allows everything except being hidden.
func DefaultPermissions() Permissions {
	return Permissions{CanPublish: true, CanSubscribe: true, CanPublishData: true, CanUpdateMetadata: true}
}

// Timing holds the intervals of the worker; zero values select the defaults of agents-js.
type Timing struct {
	Ping         time.Duration // 1 s: how often the worker pings
	PongTimeout  time.Duration // 2 s: a connection that does not answer is closed
	Status       time.Duration // 1.5 s: how often load and status are reported
	Registration time.Duration // 10 s: how long the server has to answer the registration
	Assignment   time.Duration // 7.5 s: how long an accepted job waits for its assignment
	RetryStep    time.Duration // 2 s: retry n waits n steps
	RetryMax     time.Duration // 10 s
	Write        time.Duration // 10 s: one write to the socket
}

func (t Timing) withDefaults() Timing {
	def := func(d *time.Duration, v time.Duration) {
		if *d <= 0 {
			*d = v
		}
	}
	def(&t.Ping, time.Second)
	def(&t.PongTimeout, 2*time.Second)
	def(&t.Status, 1500*time.Millisecond)
	def(&t.Registration, 10*time.Second)
	def(&t.Assignment, 7500*time.Millisecond)
	def(&t.RetryStep, 2*time.Second)
	def(&t.RetryMax, 10*time.Second)
	def(&t.Write, 10*time.Second)
	return t
}

// Options configure a Worker.
type Options struct {
	// URL is the LiveKit server, http(s):// or ws(s)://. APIKey and APISecret sign the token the
	// worker connects with.
	URL, APIKey, APISecret string
	// AgentName enables explicit dispatch: jobs are offered only for dispatches that name it.
	// Empty means the worker is offered a job for every new room.
	AgentName string
	// Deployment is the deployment this worker serves (LiveKit Cloud: LIVEKIT_AGENT_DEPLOYMENT).
	Deployment string
	// WorkerToken is the token LiveKit Cloud issues to a deployed agent; empty when self hosted.
	WorkerToken string
	// JobType is the kind of job this worker takes; the zero value is JT_ROOM.
	JobType livekit.JobType
	// Permissions default to DefaultPermissions.
	Permissions *Permissions
	// Version is reported at registration.
	Version string
	// MaxRetry is how many times a lost connection is retried before Run fails; default 10.
	MaxRetry int
	// MaxJobs limits the jobs run at once; zero is no limit. A job offered beyond it is rejected.
	MaxJobs int
	// Load reports the load, 0 to 1, every Timing.Status. The default is the share of MaxJobs
	// in use (0 without MaxJobs). agents-js samples the CPU instead.
	Load func(ctx context.Context, activeJobs int) (float64, error)
	// LoadThreshold is the load from which the worker reports itself full; zero or less never.
	LoadThreshold float64
	// DrainTimeout bounds Drain; default one hour.
	DrainTimeout time.Duration
	Timing       Timing

	// Request decides on an offered job by calling req.Accept or req.Reject. An error or no
	// answer rejects the job (agents-js only logs the second case). The default accepts.
	Request func(ctx context.Context, req *JobRequest) error
	// Run is the agent of an assigned job. It must return when ctx ends (the job was terminated
	// or the worker closed). An error reports the job as failed.
	Run func(ctx context.Context, job *Job) error

	Log *slog.Logger
}

// AcceptArgs say how the agent appears in the room.
type AcceptArgs struct {
	Name       string
	Identity   string // default "agent-<job id>"
	Metadata   string
	Attributes map[string]string
}

// JobRequest is an offered job.
type JobRequest struct {
	Info     *livekit.Job
	Resuming bool

	w        *Worker
	mu       sync.Mutex
	answered bool
	accepted *AcceptArgs
	assign   chan *livekit.JobAssignment // where the assignment of an accepted job arrives; made by Accept, so it exists whenever accepted does
}

// Accept takes the job. Only the first answer counts.
func (r *JobRequest) Accept(args AcceptArgs) {
	r.mu.Lock()
	if r.answered {
		r.mu.Unlock()
		return
	}
	r.answered = true
	if args.Identity == "" {
		args.Identity = "agent-" + r.Info.GetId()
	}
	r.accepted = &args
	r.assign = make(chan *livekit.JobAssignment, 1)
	assign := r.assign
	r.mu.Unlock()
	// The assignment can arrive at once, so it is awaited before the answer is sent.
	r.w.expect(r.Info.GetId(), assign)
	attrs := map[string]string{}
	maps.Copy(attrs, args.Attributes)
	attrs[AttributeAgentName] = r.w.opts.AgentName
	r.w.send(&livekit.WorkerMessage{Message: &livekit.WorkerMessage_Availability{Availability: &livekit.AvailabilityResponse{
		JobId: r.Info.GetId(), Available: true,
		ParticipantIdentity: args.Identity, ParticipantName: args.Name,
		ParticipantMetadata: args.Metadata, ParticipantAttributes: attrs,
	}}})
}

// Reject declines the job. Only the first answer counts.
func (r *JobRequest) Reject() {
	r.mu.Lock()
	if r.answered {
		r.mu.Unlock()
		return
	}
	r.answered = true
	r.mu.Unlock()
	r.w.send(&livekit.WorkerMessage{Message: &livekit.WorkerMessage_Availability{Availability: &livekit.AvailabilityResponse{
		JobId: r.Info.GetId(), Available: false,
	}}})
}

// Job is an assigned job: what the agent needs to join the room.
type Job struct {
	Info *livekit.Job
	// URL and Token join the room as the agent (the assignment's, else the worker's URL).
	URL, Token string
	WorkerID   string
	Accepted   AcceptArgs
}

// Join joins the job's room as the agent, with the identity, name and attributes the worker
// accepted. The returned context ends when ctx ends or the room is gone (closed by the server,
// the agent removed or the connection lost for good): the job is over then, as in agents-js,
// and Run should return. The caller disconnects the room when it is done.
func (j *Job) Join(ctx context.Context, cb *lksdk.RoomCallback, opts ...lksdk.ConnectOption) (*lksdk.Room, context.Context, error) {
	jctx, cancel := context.WithCancel(ctx)
	if cb == nil {
		cb = &lksdk.RoomCallback{}
	}
	wrapped := *cb
	prev, prevReason := cb.OnDisconnected, cb.OnDisconnectedWithReason
	wrapped.OnDisconnected = func() {
		if prev != nil {
			prev()
		}
		cancel()
	}
	wrapped.OnDisconnectedWithReason = func(reason lksdk.DisconnectionReason) {
		if prevReason != nil {
			prevReason(reason)
		}
		cancel()
	}
	room, err := lksdk.ConnectToRoomWithToken(wsURL(j.URL), j.Token, &wrapped, opts...)
	if err != nil {
		cancel()
		return nil, nil, fmt.Errorf("agent: join room %s: %w", j.Info.GetRoom().GetName(), err)
	}
	return room, jctx, nil
}

// wsURL turns an http(s) URL into the ws(s) URL the room client expects.
func wsURL(u string) string {
	switch {
	case strings.HasPrefix(u, "https://"):
		return "wss://" + u[len("https://"):]
	case strings.HasPrefix(u, "http://"):
		return "ws://" + u[len("http://"):]
	}
	return u
}

type activeJob struct {
	job    *Job
	cancel context.CancelFunc
	done   chan struct{}
}

// Worker is one registered worker. Create it with New and call Run.
type Worker struct {
	opts Options
	log  *slog.Logger

	mu       sync.Mutex
	id       string
	reg      *conn // the connection that registered; nil until one does
	queue    []*livekit.WorkerMessage
	pending  map[string]chan *livekit.JobAssignment
	jobs     map[string]*activeJob
	draining bool
	healthy  bool
	wg       sync.WaitGroup
	base     context.Context
}

// Errors of Run.
var (
	ErrRunning = errors.New("agent: worker is already running")
)

// New validates the options and returns a worker.
func New(opts Options) (*Worker, error) {
	switch {
	case opts.URL == "":
		return nil, errors.New("agent: URL is required")
	case opts.APIKey == "" || opts.APISecret == "":
		return nil, errors.New("agent: APIKey and APISecret are required")
	case opts.Run == nil:
		return nil, errors.New("agent: Run is required")
	}
	if opts.MaxRetry <= 0 {
		opts.MaxRetry = 10
	}
	if opts.DrainTimeout <= 0 {
		opts.DrainTimeout = time.Hour
	}
	if opts.Version == "" {
		opts.Version = "robotelos-voice-agent/dev"
	}
	if opts.Permissions == nil {
		p := DefaultPermissions()
		opts.Permissions = &p
	}
	if opts.Request == nil {
		opts.Request = func(_ context.Context, r *JobRequest) error { r.Accept(AcceptArgs{}); return nil }
	}
	if opts.Load == nil {
		limit := opts.MaxJobs
		opts.Load = func(_ context.Context, active int) (float64, error) {
			if limit <= 0 {
				return 0, nil
			}
			return float64(active) / float64(limit), nil
		}
	}
	opts.Timing = opts.Timing.withDefaults()
	log := opts.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if _, err := workerURL(opts.URL, opts.WorkerToken); err != nil {
		return nil, err
	}
	return &Worker{opts: opts, log: log, pending: map[string]chan *livekit.JobAssignment{}, jobs: map[string]*activeJob{}}, nil
}

// ID is the worker id the server assigned at the last registration; "unregistered" before.
func (w *Worker) ID() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.id == "" {
		return "unregistered"
	}
	return w.id
}

// Healthy reports whether the worker is registered on an open connection; for a health check.
func (w *Worker) Healthy() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.healthy
}

// ActiveJobs is how many jobs run.
func (w *Worker) ActiveJobs() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.jobs)
}

// Run connects and serves until ctx ends (it then returns nil after the jobs have stopped) or
// the connection was lost more than MaxRetry times in a row (it then returns an error).
func (w *Worker) Run(ctx context.Context) error {
	w.mu.Lock()
	if w.base != nil {
		w.mu.Unlock()
		return ErrRunning
	}
	w.base = ctx
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		w.base = nil
		w.mu.Unlock()
	}()

	var result error
	retries := 0
	for ctx.Err() == nil {
		registered, err := w.session(ctx)
		if ctx.Err() != nil {
			break
		}
		if registered {
			retries = 0
		}
		if retries >= w.opts.MaxRetry {
			result = fmt.Errorf("agent: failed to connect to %s after %d attempts: %w", w.opts.URL, retries, err)
			break
		}
		retries++
		delay := min(time.Duration(retries)*w.opts.Timing.RetryStep, w.opts.Timing.RetryMax)
		w.log.Warn("agent: lost the connection, retrying", "error", err, "retry", retries, "max", w.opts.MaxRetry, "in", delay)
		select {
		case <-ctx.Done():
		case <-time.After(delay):
		}
	}
	w.wg.Wait()
	return result
}

// Drain stops taking jobs, reports the worker full and waits for the running jobs to finish,
// at most DrainTimeout (or ctx).
func (w *Worker) Drain(ctx context.Context) error {
	w.mu.Lock()
	if w.draining {
		w.mu.Unlock()
		return nil
	}
	w.draining = true
	done := make([]chan struct{}, 0, len(w.jobs))
	for _, j := range w.jobs {
		done = append(done, j.done)
	}
	w.mu.Unlock()
	full := livekit.WorkerStatus_WS_FULL
	w.send(&livekit.WorkerMessage{Message: &livekit.WorkerMessage_UpdateWorker{UpdateWorker: &livekit.UpdateWorkerStatus{Status: &full}}})

	ctx, cancel := context.WithTimeout(ctx, w.opts.DrainTimeout)
	defer cancel()
	for _, d := range done {
		select {
		case <-d:
		case <-ctx.Done():
			return errors.New("agent: timed out draining")
		}
	}
	return nil
}

// workerURL is <url>/agent with the scheme ws or wss.
func workerURL(raw, workerToken string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("agent: invalid URL %q", raw)
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	case "ws", "wss":
	default:
		return "", fmt.Errorf("agent: URL scheme %q is not http, https, ws or wss", u.Scheme)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/agent"
	if workerToken != "" {
		q := u.Query()
		q.Set("worker_token", workerToken)
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}

// conn is one WebSocket connection.
type conn struct {
	ws    *websocket.Conn
	wmu   sync.Mutex
	write time.Duration
}

func (c *conn) send(ctx context.Context, m *livekit.WorkerMessage) error {
	b, err := proto.Marshal(m)
	if err != nil {
		return fmt.Errorf("agent: encode a message: %w", err)
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, c.write)
	defer cancel()
	return c.ws.Write(ctx, websocket.MessageBinary, b)
}

// send writes on the registered connection, or holds the message until one registers.
// Status and ping messages are not held: the next connection reports its own.
func (w *Worker) send(m *livekit.WorkerMessage) {
	w.mu.Lock()
	c := w.reg
	if c == nil {
		switch m.Message.(type) {
		case *livekit.WorkerMessage_UpdateWorker, *livekit.WorkerMessage_Ping:
		default:
			if len(w.queue) >= maxQueuedMessages {
				w.log.Warn("agent: message queue full, dropping a message")
			} else {
				w.queue = append(w.queue, m)
			}
		}
		w.mu.Unlock()
		return
	}
	w.mu.Unlock()
	if err := c.send(context.Background(), m); err != nil {
		w.log.Warn("agent: could not send a message", "error", err)
	}
}

// session runs one connection: connect, register, serve. It reports whether the server
// accepted the registration.
func (w *Worker) session(ctx context.Context) (bool, error) {
	var registered atomic.Bool
	target, _ := workerURL(w.opts.URL, w.opts.WorkerToken)
	token, err := auth.NewAccessToken(w.opts.APIKey, w.opts.APISecret).
		SetVideoGrant(&auth.VideoGrant{Agent: true}).ToJWT()
	if err != nil {
		return false, fmt.Errorf("agent: token: %w", err)
	}
	ws, _, err := websocket.Dial(ctx, target, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
	if err != nil {
		return false, fmt.Errorf("agent: connect: %w", err)
	}
	ws.SetReadLimit(readLimit)
	c := &conn{ws: ws, write: w.opts.Timing.Write}
	sctx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		w.mu.Lock()
		if w.reg == c {
			w.reg = nil
		}
		w.healthy = false
		w.mu.Unlock()
		_ = ws.CloseNow()
	}()

	perm := w.opts.Permissions
	reg := &livekit.RegisterWorkerRequest{
		Type: w.opts.JobType, AgentName: w.opts.AgentName, Deployment: w.opts.Deployment, Version: w.opts.Version,
		AllowedPermissions: &livekit.ParticipantPermission{
			CanPublish: perm.CanPublish, CanSubscribe: perm.CanSubscribe, CanPublishData: perm.CanPublishData,
			CanUpdateMetadata: perm.CanUpdateMetadata, Hidden: perm.Hidden, Agent: true, //nolint:staticcheck // agents-js still sets it; the server reads it from older workers
		},
	}
	// Registration goes first, ahead of any queued message.
	if err := c.send(sctx, &livekit.WorkerMessage{Message: &livekit.WorkerMessage_Register{Register: reg}}); err != nil {
		return false, fmt.Errorf("agent: register: %w", err)
	}

	errc := make(chan error, 1)
	fail := func(e error) {
		select {
		case errc <- e:
		default:
		}
		cancel()
	}
	var (
		pmu         sync.Mutex
		pingAt      int64
		pingTimer   *time.Timer
		registerTmr = time.AfterFunc(w.opts.Timing.Registration, func() { fail(errors.New("agent: the server did not answer the registration in time")) })
	)
	defer registerTmr.Stop()
	defer func() {
		pmu.Lock()
		if pingTimer != nil {
			pingTimer.Stop()
		}
		pmu.Unlock()
	}()

	sendPing := func() {
		pmu.Lock()
		if pingAt != 0 {
			pmu.Unlock()
			return
		}
		pingAt = time.Now().UnixMilli()
		ts := pingAt
		pingTimer = time.AfterFunc(w.opts.Timing.PongTimeout, func() { fail(errors.New("agent: the server did not answer a ping in time")) })
		pmu.Unlock()
		_ = c.send(sctx, &livekit.WorkerMessage{Message: &livekit.WorkerMessage_Ping{Ping: &livekit.WorkerPing{Timestamp: ts}}})
	}

	// Reader.
	go func() {
		first := true
		for {
			_, data, err := ws.Read(sctx)
			if err != nil {
				fail(fmt.Errorf("agent: connection closed: %w", err))
				return
			}
			var msg livekit.ServerMessage
			if err := proto.Unmarshal(data, &msg); err != nil {
				w.log.Warn("agent: unreadable message from the server", "error", err)
				continue
			}
			if first {
				r, ok := msg.Message.(*livekit.ServerMessage_Register)
				if !ok {
					fail(errors.New("agent: expected the registration answer as the first message"))
					return
				}
				first = false
				registerTmr.Stop()
				w.registered(c, r.Register)
				registered.Store(true)
				w.log.Info("agent: registered", "worker", r.Register.GetWorkerId(), "agent", w.opts.AgentName)
				sendPing()
				continue
			}
			switch m := msg.Message.(type) {
			case *livekit.ServerMessage_Availability:
				if m.Availability.GetJob() != nil {
					w.wg.Go(func() { w.offer(m.Availability) })
				}
			case *livekit.ServerMessage_Assignment:
				w.assigned(m.Assignment)
			case *livekit.ServerMessage_Termination:
				w.terminate(m.Termination.GetJobId())
			case *livekit.ServerMessage_Pong:
				pmu.Lock()
				if pingAt != 0 && pingAt == m.Pong.GetLastTimestamp() {
					pingTimer.Stop()
					pingAt = 0
				}
				pmu.Unlock()
			case *livekit.ServerMessage_GoAway:
				w.log.Warn("agent: the server asked the worker to go away; not handled yet")
			}
		}
	}()

	ping := time.NewTicker(w.opts.Timing.Ping)
	status := time.NewTicker(w.opts.Timing.Status)
	defer ping.Stop()
	defer status.Stop()
	for {
		select {
		case <-sctx.Done():
			select {
			case e := <-errc:
				return registered.Load(), e
			default:
				return registered.Load(), ctx.Err()
			}
		case <-ping.C:
			if w.isRegistered(c) {
				sendPing()
			}
		case <-status.C:
			if w.isRegistered(c) {
				w.reportStatus(sctx)
			}
		}
	}
}

func (w *Worker) isRegistered(c *conn) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.reg == c
}

// registered stores the worker id, tells the server which jobs still run (after a reconnect)
// and releases the queue, in that order.
func (w *Worker) registered(c *conn, r *livekit.RegisterWorkerResponse) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.id = r.GetWorkerId()
	if len(w.jobs) > 0 {
		var ids []string
		var jobs []*livekit.Job
		for id, j := range w.jobs {
			cp := proto.Clone(j.job.Info).(*livekit.Job)
			if cp.State == nil {
				cp.State = &livekit.JobState{}
			}
			cp.State.ParticipantIdentity = j.job.Accepted.Identity
			ids = append(ids, id)
			jobs = append(jobs, cp)
		}
		_ = c.send(context.Background(), &livekit.WorkerMessage{Message: &livekit.WorkerMessage_MigrateJob{MigrateJob: &livekit.MigrateJobRequest{JobIds: ids, Jobs: jobs}}})
	}
	for _, m := range w.queue {
		_ = c.send(context.Background(), m)
	}
	w.queue = nil
	w.reg = c
	w.healthy = true
}

func (w *Worker) reportStatus(ctx context.Context) {
	w.mu.Lock()
	draining, active := w.draining, len(w.jobs)
	w.mu.Unlock()
	st := livekit.WorkerStatus_WS_AVAILABLE
	load := 1.0
	if !draining {
		l, err := w.opts.Load(ctx, active)
		if err != nil {
			w.log.Warn("agent: could not measure the load", "error", err)
			return
		}
		load = l
		if w.opts.LoadThreshold > 0 && l >= w.opts.LoadThreshold {
			st = livekit.WorkerStatus_WS_FULL
		}
	} else {
		st = livekit.WorkerStatus_WS_FULL
	}
	w.send(&livekit.WorkerMessage{Message: &livekit.WorkerMessage_UpdateWorker{UpdateWorker: &livekit.UpdateWorkerStatus{Status: &st, Load: float32(load)}}})
}

// expect registers an assignment the worker is about to ask for: it arrives on ch.
func (w *Worker) expect(jobID string, ch chan *livekit.JobAssignment) {
	w.mu.Lock()
	w.pending[jobID] = ch
	w.mu.Unlock()
}

func (w *Worker) assigned(a *livekit.JobAssignment) {
	if a.GetJob() == nil {
		return
	}
	w.mu.Lock()
	ch, ok := w.pending[a.Job.Id]
	delete(w.pending, a.Job.Id)
	w.mu.Unlock()
	if !ok {
		w.log.Warn("agent: assignment for an unknown job", "job", a.Job.Id)
		return
	}
	ch <- a
}

func (w *Worker) terminate(jobID string) {
	w.mu.Lock()
	j := w.jobs[jobID]
	w.mu.Unlock()
	if j != nil {
		j.cancel()
	}
}

// offer handles one offered job: ask the Request function, wait for the assignment, run.
func (w *Worker) offer(a *livekit.AvailabilityRequest) {
	req := &JobRequest{Info: a.Job, Resuming: a.Resuming, w: w}
	w.mu.Lock()
	draining, full := w.draining, w.opts.MaxJobs > 0 && len(w.jobs) >= w.opts.MaxJobs
	base := w.base
	w.mu.Unlock()
	if base == nil {
		return
	}
	w.log.Info("agent: job offered", "job", a.Job.Id, "room", a.Job.GetRoom().GetName(), "resuming", a.Resuming)
	if draining || full {
		req.Reject()
		return
	}
	func() {
		defer func() {
			if r := recover(); r != nil {
				w.log.Error("agent: the request function panicked", "panic", r)
			}
		}()
		if err := w.opts.Request(base, req); err != nil {
			w.log.Warn("agent: the request function failed", "error", err)
		}
	}()
	req.mu.Lock()
	accepted, ch := req.accepted, req.assign
	req.mu.Unlock()
	if accepted == nil {
		req.Reject() // no answer, or an answer of Reject: Reject is a no-op the second time
		return
	}

	// ch is the one Accept made: an assignment that came in before this point is already in it.
	var asg *livekit.JobAssignment
	select {
	case asg = <-ch:
	case <-time.After(w.opts.Timing.Assignment):
		w.mu.Lock()
		delete(w.pending, a.Job.Id)
		w.mu.Unlock()
		w.log.Warn("agent: the assignment did not arrive in time", "job", a.Job.Id)
		return
	case <-base.Done():
		return
	}
	w.start(base, asg, *accepted)
}

func (w *Worker) start(base context.Context, asg *livekit.JobAssignment, args AcceptArgs) {
	jctx, cancel := context.WithCancel(base)
	url := w.opts.URL
	if asg.Url != nil && *asg.Url != "" {
		url = *asg.Url
	}
	job := &Job{Info: asg.Job, URL: url, Token: asg.Token, WorkerID: w.ID(), Accepted: args}
	aj := &activeJob{job: job, cancel: cancel, done: make(chan struct{})}
	w.mu.Lock()
	w.jobs[asg.Job.Id] = aj
	w.mu.Unlock()
	w.jobStatus(asg.Job.Id, livekit.JobStatus_JS_RUNNING, "")

	w.wg.Go(func() {
		defer close(aj.done)
		var err error
		func() {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("agent: the job panicked: %v", r)
				}
			}()
			err = w.opts.Run(jctx, job)
		}()
		cancel()
		w.mu.Lock()
		delete(w.jobs, asg.Job.Id)
		w.mu.Unlock()
		if err != nil && !errors.Is(err, context.Canceled) {
			w.log.Warn("agent: the job failed", "job", asg.Job.Id, "error", err)
			w.jobStatus(asg.Job.Id, livekit.JobStatus_JS_FAILED, err.Error())
			return
		}
		w.jobStatus(asg.Job.Id, livekit.JobStatus_JS_SUCCESS, "")
	})
}

func (w *Worker) jobStatus(id string, st livekit.JobStatus, msg string) {
	w.send(&livekit.WorkerMessage{Message: &livekit.WorkerMessage_UpdateJob{UpdateJob: &livekit.UpdateJobStatus{JobId: id, Status: st, Error: msg}}})
}
