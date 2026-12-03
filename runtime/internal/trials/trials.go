// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/internal/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evals"
)

// Config is what Start and Resume need.
type Config struct {
	Dir string
	// Job carries what only the caller knows: the source of the specs, the name of the token
	// variable, the discovery address. The rest of job.json comes from the other fields.
	Job     Job
	Specs   []evals.Spec
	Target  e2e.Target // with the token
	Options e2e.Options
	// Fresh is what the target states now. Start stores it. Resume refuses when it differs from the
	// stored statement, and retries an UNKNOWN attempt only when its effects mode is sandbox.
	Fresh Statement
	// Now is the wall clock; nil: time.Now.
	Now func() time.Time
	// CloseConversation closes the conversation of an old attempt before a retry; nil: CloseConversation.
	CloseConversation func(ctx context.Context, t e2e.Target, conversationID string) error
	// Lock is the lock of Dir when the caller already holds it; nil: Start and Resume take it and let it go.
	Lock *DirLock
	// Trial adapts the options of one trial to its persona of a matrix (empty without one) and its repeat; nil: the options as they are.
	Trial func(persona string, repeat int, o e2e.Options) e2e.Options
}

func (c Config) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Start makes a job directory for the specs and runs every trial. A directory that holds a job is
// refused: it is continued with Resume.
func Start(ctx context.Context, c Config) (e2e.Report, error) {
	if err := c.check(); err != nil {
		return e2e.Report{}, err
	}
	release, err := c.lock()
	if err != nil {
		return e2e.Report{}, err
	}
	defer release()
	if exists(filepath.Join(c.Dir, "job.json")) {
		return e2e.Report{}, refuse("%s holds a job already: continue it with robotelos test resume", c.Dir)
	}
	job := c.Job
	job.Format, job.CreatedAt, job.Specs, job.Statement = JobFormat, c.now().UTC(), digestsOf(c.Specs), c.Fresh
	job.Driving = drivingDigests(c.Specs)
	job.ToolVersion = cmp.Or(job.ToolVersion, toolVersion())
	job.K, job.Profile, job.Evidence = max(c.Options.K, 1), c.Options.Profile, string(c.Options.Evidence)
	job.QuietMS, job.FirstWaitMS, job.Channel = c.Options.Quiet.Milliseconds(), c.Options.FirstWait.Milliseconds(), "text"
	job.Target.URL, job.Target.Transport, job.Target.Agent = c.Target.URL, c.Target.Transport, c.Target.Agent
	job.Target.InspectURL, job.Target.EffectsURL = c.Target.InspectURL, c.Target.EffectURL
	plan := buildPlan(job)
	if err := mkdirDurable(filepath.Join(c.Dir, "trials"), c.Dir); err != nil {
		return e2e.Report{}, fmt.Errorf("create the job directory: %w", err)
	}
	if err := writeJSON(filepath.Join(c.Dir, "plan.json"), plan); err != nil {
		return e2e.Report{}, err
	}
	// job.json is the mark of a job: it is written after the plan.
	if err := writeJSON(filepath.Join(c.Dir, "job.json"), job); err != nil {
		return e2e.Report{}, err
	}
	return execute(ctx, c, job, plan)
}

// Resume continues the job of the directory: finished attempts are kept, what was never started is
// run, and an attempt with an intent and no result stays UNKNOWN unless it may be run again (a
// sandbox target, the old deadline passed, its conversation closed).
func Resume(ctx context.Context, c Config) (e2e.Report, error) {
	if err := c.check(); err != nil {
		return e2e.Report{}, err
	}
	release, err := c.lock()
	if err != nil {
		return e2e.Report{}, err
	}
	defer release()
	job, err := ReadJob(c.Dir)
	if err != nil {
		return e2e.Report{}, err
	}
	plan, err := ReadPlan(c.Dir)
	if err != nil {
		return e2e.Report{}, err
	}
	if err := verifyJob(c, job, plan); err != nil {
		return e2e.Report{}, err
	}
	return execute(ctx, c, job, plan)
}

func (c Config) check() error {
	if c.Dir == "" {
		return refuse("no job directory")
	}
	if c.Options.Channel != nil {
		return refuse("a job directory holds runs over the text channel only")
	}
	seen := map[string]bool{}
	for _, s := range c.Specs {
		if seen[s.ID] {
			return refuse("two specs have the id %q: a job needs one cell per spec", s.ID)
		}
		seen[s.ID] = true
	}
	return nil
}

func (c Config) lock() (func(), error) {
	if c.Lock != nil {
		return func() {}, nil
	}
	l, err := Lock(c.Dir)
	if err != nil {
		return nil, err
	}
	return func() { _ = l.Release() }, nil
}

// ReadJob reads job.json of a job directory.
func ReadJob(dir string) (Job, error) {
	var j Job
	if err := readJSON(filepath.Join(dir, "job.json"), &j); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Job{}, refuse("%s holds no job (no job.json)", dir)
		}
		return Job{}, err
	}
	if j.Format != JobFormat {
		return Job{}, refuse("job.json of %s has the layout %q, not %q", dir, j.Format, JobFormat)
	}
	return j, nil
}

// ReadPlan reads plan.json of a job directory.
func ReadPlan(dir string) (Plan, error) {
	var p Plan
	if err := readJSON(filepath.Join(dir, "plan.json"), &p); err != nil {
		return Plan{}, err
	}
	if p.Format != planFormat {
		return Plan{}, refuse("plan.json of %s has the layout %q, not %q", dir, p.Format, planFormat)
	}
	return p, nil
}

func verifyJob(c Config, job Job, plan Plan) error {
	if c.Fresh != job.Statement {
		return refuse("the target now states environment %q, effects %q; the job was started against environment %q, effects %q",
			c.Fresh.Environment, c.Fresh.Effects, job.Statement.Environment, job.Statement.Effects)
	}
	have := digestsOf(c.Specs)
	if !slices.Equal(have, job.Specs) {
		return refuse("the specs are not those of the job: %s", describeSpecDifference(job.Specs, have))
	}
	if !slices.Equal(job.personaNames(), c.Job.personaNames()) {
		return refuse("the personas are not those the job was started with: the job has %q", job.personaNames())
	}
	for _, cl := range job.cells() {
		if !samePersona(job.ref(cl.persona, cl.spec), c.Job.ref(cl.persona, cl.spec)) {
			return refuse("the persona of spec %s%s is not the one the job was started with: its file changed, or another one was given", cl.spec, ofPersona(cl.persona))
		}
	}
	if k := max(c.Options.K, 1); k != job.K {
		return refuse("the job has %d runs per spec, not %d", job.K, k)
	}
	if c.Options.Profile != job.Profile {
		return refuse("the job has the profile %q, not %q", job.Profile, c.Options.Profile)
	}
	for _, f := range [][3]string{{"judge model", job.JudgeModel, c.Job.JudgeModel}, {"judge model address", job.JudgeURL, c.Job.JudgeURL}} {
		if f[1] != f[2] {
			return refuse("the job has the %s %q, not %q", f[0], f[1], f[2])
		}
	}
	given := c.Job.fields()
	for i, f := range job.fields() {
		if f[1] != given[i][1] {
			return refuse("the job has the %s %q, not %q", f[0], f[1], given[i][1])
		}
	}
	if !slices.Equal(buildPlan(job).Trials, plan.Trials) {
		return refuse("plan.json does not follow from job.json")
	}
	return nil
}

func describeSpecDifference(want, have []SpecDigest) string {
	byID := map[string]string{}
	for _, h := range have {
		byID[h.ID] = h.Digest
	}
	for _, w := range want {
		switch d, ok := byID[w.ID]; {
		case !ok:
			return fmt.Sprintf("spec %s is missing", w.ID)
		case d != w.Digest:
			return fmt.Sprintf("the digest of spec %s changed", w.ID)
		}
		delete(byID, w.ID)
	}
	for id := range byID {
		return fmt.Sprintf("spec %s is not in the job", id)
	}
	return "the order of the specs changed"
}

func digestsOf(specs []evals.Spec) []SpecDigest {
	out := make([]SpecDigest, len(specs))
	for i, s := range specs {
		raw, _ := json.Marshal(s) // a spec is plain data
		out[i] = SpecDigest{ID: s.ID, Digest: digest(raw)}
	}
	return out
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// buildPlan is the trials of a job: K repeats of every cell. A cell is what a trial is of: the spec as
// it is, the profile and the channel, and in a persona matrix the persona and the digest of its file.
func buildPlan(job Job) Plan {
	p := Plan{Format: planFormat}
	digestOf := map[string]string{}
	for _, s := range job.Specs {
		digestOf[s.ID] = s.Digest
	}
	for _, c := range job.cells() {
		of := []string{digestOf[c.spec], job.Profile, job.Channel}
		if c.persona != "" {
			of = append(of, c.persona, job.personaFiles(c.persona)[c.spec].Digest)
		}
		id := digest([]byte(strings.Join(of, "\x00")))[:12]
		for r := 1; r <= job.K; r++ {
			p.Trials = append(p.Trials, PlanTrial{ID: id + "-r" + strconv.Itoa(r), Cell: id, SpecID: c.spec, SpecDigest: digestOf[c.spec], Repeat: r, Persona: c.persona})
		}
	}
	return p
}

func toolVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "devel"
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func readJSON(path string, into any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return refuse("%s cannot be read: %v", path, err)
	}
	return nil
}

func writeJSON(path string, v any) error {
	_, err := writeJSONBytes(path, v)
	return err
}

func writeJSONBytes(path string, v any) ([]byte, error) {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", path, err)
	}
	raw = append(raw, '\n')
	if err := WriteFileAtomic(path, raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// writeOnceBytes writes a file that must not exist yet.
func writeOnceBytes(path string, v any) ([]byte, error) {
	if exists(path) {
		return nil, fmt.Errorf("%s was written already", path)
	}
	return writeJSONBytes(path, v)
}

func newAttemptID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "att_" + hex.EncodeToString(b)
}

// attemptState is one attempt directory that was started: it has an intent.
type attemptState struct {
	N      int
	Dir    string
	Intent Intent
	Record *AttemptRecord // nil: the attempt is UNKNOWN
}

type trialState struct {
	Trial    PlanTrial
	Dir      string
	Attempts []attemptState // started attempts, by number
}

func (s trialState) last() *attemptState {
	if len(s.Attempts) == 0 {
		return nil
	}
	return &s.Attempts[len(s.Attempts)-1]
}

func (s trialState) unknown() []attemptState {
	var out []attemptState
	for _, a := range s.Attempts {
		if a.Record == nil {
			out = append(out, a)
		}
	}
	return out
}

func (s trialState) next() int {
	if l := s.last(); l != nil {
		return l.N + 1
	}
	return 1
}

// readTrial reads what is on disk of one trial and checks every finished attempt against its digests.
// An attempt directory without an intent was never started and is not listed.
func readTrial(dir string, t PlanTrial) (trialState, error) {
	st := trialState{Trial: t, Dir: filepath.Join(dir, "trials", t.ID)}
	entries, err := os.ReadDir(st.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, fmt.Errorf("list %s: %w", st.Dir, err)
	}
	for _, e := range entries {
		n, ok := strings.CutPrefix(e.Name(), "attempt-")
		m, convErr := strconv.Atoi(n)
		if !e.IsDir() || !ok || convErr != nil || m < 1 {
			continue
		}
		a := attemptState{N: m, Dir: filepath.Join(st.Dir, e.Name())}
		if !exists(filepath.Join(a.Dir, "intent.json")) {
			continue
		}
		if err := readJSON(filepath.Join(a.Dir, "intent.json"), &a.Intent); err != nil {
			return st, err
		}
		if a.Intent.Trial != t.ID || a.Intent.Attempt != m || a.Intent.AttemptID == "" {
			return st, refuse("%s: intent.json does not belong to this attempt", a.Dir)
		}
		if exists(filepath.Join(a.Dir, "attempt.json")) {
			rec, err := verifyAttempt(a)
			if err != nil {
				return st, err
			}
			a.Record = &rec
		}
		st.Attempts = append(st.Attempts, a)
	}
	slices.SortFunc(st.Attempts, func(a, b attemptState) int { return a.N - b.N })
	return st, nil
}

// verifyAttempt reads attempt.json and checks that every file it names has the digest it carries and
// that no other file is in the directory. A *.tmp file is what a crash leaves behind: it is skipped.
func verifyAttempt(a attemptState) (AttemptRecord, error) {
	var rec AttemptRecord
	if err := readJSON(filepath.Join(a.Dir, "attempt.json"), &rec); err != nil {
		return rec, err
	}
	if rec.Format != attemptFormat || rec.AttemptID != a.Intent.AttemptID || rec.Attempt != a.N {
		return rec, refuse("%s: attempt.json does not belong to this attempt", a.Dir)
	}
	for _, must := range []string{"intent.json", "trajectory.json", "scores.json"} {
		if rec.Files[must] == "" {
			return rec, refuse("%s: attempt.json carries no digest of %s", a.Dir, must)
		}
	}
	for name, want := range rec.Files {
		raw, err := os.ReadFile(filepath.Join(a.Dir, name))
		if err != nil {
			return rec, refuse("%s: %s is named by attempt.json and cannot be read: %v", a.Dir, name, err)
		}
		if got := digest(raw); got != want {
			return rec, refuse("%s: the digest of %s is %s, attempt.json says %s: the attempt was changed after it was committed", a.Dir, name, got, want)
		}
	}
	entries, err := os.ReadDir(a.Dir)
	if err != nil {
		return rec, fmt.Errorf("list %s: %w", a.Dir, err)
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || name == "attempt.json" || strings.HasSuffix(name, ".tmp") {
			continue
		}
		if _, listed := rec.Files[name]; !listed {
			return rec, refuse("%s: %s is not covered by a digest of attempt.json", a.Dir, name)
		}
	}
	return rec, nil
}

// execute runs what is left of the plan and writes result.json.
func execute(ctx context.Context, c Config, job Job, plan Plan) (e2e.Report, error) {
	specByID := make(map[string]evals.Spec, len(c.Specs))
	for _, s := range c.Specs {
		specByID[s.ID] = s
	}
	states := make(map[string]trialState, len(plan.Trials))
	now := c.now()
	for _, t := range plan.Trials {
		st, err := readTrial(c.Dir, t)
		if err != nil {
			return e2e.Report{}, err
		}
		for _, a := range st.Attempts {
			if now.Before(a.Intent.StartedAt) {
				return e2e.Report{}, refuse("the wall clock (%s) is earlier than the start of %s (%s): the clock went back, and the deadlines of the attempts cannot be trusted",
					now.UTC().Format(time.RFC3339), a.Dir, a.Intent.StartedAt.Format(time.RFC3339))
			}
		}
		states[t.ID] = st
	}
	o := c.Options
	o.K = max(o.K, 1)
	o.Quiet = e2e.QuietFor(o.Profile, o.Quiet)
	if o.Environment == "" {
		o.Environment = job.Statement.Environment
	}
	r := &runner{c: c, o: o, notes: map[string]string{}, overrides: map[string]e2e.RunResult{}}
	finished := func(id string) bool {
		st := states[id]
		l := st.last()
		return l != nil && l.Record != nil
	}
	unfinished := 0
	for _, t := range plan.Trials {
		if !finished(t.ID) {
			unfinished++
		}
	}
	r.o.InFlight = min(max(o.Parallel, 1), unfinished)
	sem := make(chan struct{}, max(o.Parallel, 1))
	var wg sync.WaitGroup
	for _, t := range plan.Trials {
		st := states[t.ID]
		if finished(t.ID) {
			continue
		}
		if ctx.Err() != nil {
			r.cut.Store(true)
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			r.runTrial(ctx, st, specByID[t.SpecID])
		}()
	}
	wg.Wait()

	// Read the disk again: it is the record, and a trial with an UNKNOWN attempt stays UNKNOWN.
	byCell := map[cell][]e2e.RunResult{}
	for _, t := range plan.Trials {
		run, ok, err := r.resultOf(c.Dir, t)
		if err != nil {
			return e2e.Report{}, err
		}
		if ok {
			if run.Verdict == evals.VerdictUnknown {
				run.Persona = job.ref(t.Persona, t.SpecID) // the job says with what the attempt was made
			}
			job.withVersion(&run, t.Persona, t.SpecID)
			key := cell{t.SpecID, t.Persona}
			byCell[key] = append(byCell[key], run)
		}
	}
	report := e2e.BuildReport(c.Target, o, job.resultsByCell(byCell))
	report.Cancelled = r.cut.Load()
	raw, err := e2e.EncodeReport(report)
	if err != nil {
		return report, fmt.Errorf("encode the result: %w", err)
	}
	if err := WriteFileAtomic(filepath.Join(c.Dir, "result.json"), raw); err != nil {
		return report, err
	}
	return report, nil
}

type runner struct {
	c Config
	o e2e.Options

	mu        sync.Mutex
	notes     map[string]string        // why an UNKNOWN trial was not run again, by trial
	overrides map[string]e2e.RunResult // a result that could not be stored
	cut       atomic.Bool              // a cancel left a trial unmade or cut one short
}

func (r *runner) note(trial, text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.notes[trial] = text
}

func (r *runner) override(trial string, res e2e.RunResult) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.overrides[trial] = res
}

// resultOf is the run of a trial as result.json holds it. A trial with any UNKNOWN attempt is UNKNOWN,
// whatever a later attempt found: the retry is stored in its own directory and does not hide the old one.
func (r *runner) resultOf(dir string, t PlanTrial) (e2e.RunResult, bool, error) {
	r.mu.Lock()
	override, overridden := r.overrides[t.ID]
	note := r.notes[t.ID]
	r.mu.Unlock()
	st, err := readTrial(dir, t)
	if err != nil {
		return e2e.RunResult{}, false, err
	}
	if unknown := st.unknown(); len(unknown) > 0 {
		var parts []string
		for _, a := range unknown {
			parts = append(parts, fmt.Sprintf("attempt %d has an intent and no result (started %s, deadline %s): the target may have been touched and what happened is not known",
				a.N, a.Intent.StartedAt.Format(time.RFC3339), a.Intent.Deadline.Format(time.RFC3339)))
		}
		if l := st.last(); l != nil && l.Record != nil {
			parts = append(parts, fmt.Sprintf("attempt %d ran again and finished with %s; it is stored and does not clear the unknown attempt", l.N, l.Record.Verdict))
		}
		if note != "" {
			parts = append(parts, note)
		}
		if overridden {
			// The attempt could not be committed: what is on disk is an intent and no result.
			parts = append(parts, override.Error)
		}
		return e2e.RunResult{Verdict: evals.VerdictUnknown, Error: strings.Join(parts, "; ")}, true, nil
	}
	if overridden {
		return override, true, nil // nothing was started on disk: the run was not made
	}
	l := st.last()
	if l == nil {
		return e2e.RunResult{}, false, nil // not run: the job was cancelled first
	}
	var tr Trajectory
	var sc Scores
	if err := readJSON(filepath.Join(l.Dir, "trajectory.json"), &tr); err != nil {
		return e2e.RunResult{}, false, err
	}
	if err := readJSON(filepath.Join(l.Dir, "scores.json"), &sc); err != nil {
		return e2e.RunResult{}, false, err
	}
	return joinRun(tr, sc), true, nil
}

// runTrial runs the next attempt of a trial that has none, or none that finished: a trial whose
// last attempt is UNKNOWN is run again only when mayRetry says so.
func (r *runner) runTrial(ctx context.Context, st trialState, spec evals.Spec) {
	if l := st.last(); l != nil {
		if reason := r.mayRetry(ctx, *l, spec); reason != "" {
			if ctx.Err() != nil {
				r.cut.Store(true)
			}
			r.note(st.Trial.ID, reason)
			return
		}
	}
	r.attempt(ctx, st, spec, st.next())
}

// mayRetry is "" when the UNKNOWN attempt a may be followed by a new one, else the reason it may not.
func (r *runner) mayRetry(ctx context.Context, a attemptState, spec evals.Spec) string {
	switch {
	case r.c.Fresh.Effects != protocol.EffectsSandbox:
		return fmt.Sprintf("attempt %d stays UNKNOWN: the target does not state that its effects are a sandbox (%q), so nothing is run again", a.N, r.c.Fresh.Effects)
	case !r.c.now().After(a.Intent.Deadline):
		return fmt.Sprintf("attempt %d stays UNKNOWN until its deadline %s has passed", a.N, a.Intent.Deadline.Format(time.RFC3339))
	}
	conv := filepath.Join(a.Dir, "conversation.json")
	if exists(conv) {
		var rec ConversationRecord
		if err := readJSON(conv, &rec); err != nil {
			return fmt.Sprintf("attempt %d stays UNKNOWN: its conversation.json cannot be read: %v", a.N, err)
		}
		closer := r.c.CloseConversation
		if closer == nil {
			closer = CloseConversation
		}
		closeErr := closer(ctx, r.c.Target, rec.ConversationID)
		switch {
		case closeErr == nil, len(spec.ExpectedEffects) == 0:
			// Closed, or the spec judges no effect that a late action of the old agent could add to.
			return ""
		}
		// The conversation cannot be closed (the protocol lets an owner remove agents from a group
		// only, so a direct conversation stays open). The retry goes ahead only when every effect
		// of the provider names its conversation: the old one's late effects then do not count.
		if err := effectsAreAttributed(ctx, r.c.Target.EffectURL); err != nil {
			return fmt.Sprintf("attempt %d stays UNKNOWN: its conversation %s could not be closed (%v) and there is no effect attribution to fall back on: %v", a.N, rec.ConversationID, closeErr, err)
		}
		return ""
	}
	// No conversation is known: the old runner may still have started one. A spec that judges effects
	// can then only be run again when the provider says for every effect which conversation caused it.
	if len(spec.ExpectedEffects) > 0 {
		if err := effectsAreAttributed(ctx, r.c.Target.EffectURL); err != nil {
			return fmt.Sprintf("attempt %d stays UNKNOWN, no retry without effect attribution to a conversation: %v", a.N, err)
		}
	}
	return ""
}

// attempt writes the intent, runs the spec once and commits the result. The disk is the record. A
// run that the cancel of the job cut short is not a result and stays UNKNOWN; one that was cancelled only in its judging is committed.
func (r *runner) attempt(ctx context.Context, st trialState, spec evals.Spec, n int) {
	dir := filepath.Join(st.Dir, "attempt-"+strconv.Itoa(n))
	fail := func(format string, a ...any) {
		r.override(st.Trial.ID, e2e.RunResult{Verdict: evals.VerdictTechnicalError, Error: fmt.Sprintf(format, a...)})
	}
	// A cancel may have come while the trial waited for its turn or while its old conversation was closed: nothing is started then.
	if ctx.Err() != nil {
		r.cut.Store(true)
		return
	}
	if err := mkdirDurable(dir, r.c.Dir); err != nil {
		fail("%v", err)
		return
	}
	started := r.c.now().UTC()
	intent := Intent{Format: intentFormat, AttemptID: newAttemptID(), Trial: st.Trial.ID, Attempt: n, StartedAt: started, Deadline: started.Add(e2e.AttemptBudget(spec, r.o))}
	intentRaw, err := writeJSONBytes(filepath.Join(dir, "intent.json"), intent)
	if err != nil {
		fail("write the intent of %s, so the target was not contacted: %v", dir, err)
		return
	}

	o := r.o
	if r.c.Trial != nil {
		o = r.c.Trial(st.Trial.Persona, st.Trial.Repeat, o)
	}
	o.Deadline = intent.Deadline
	var convRaw []byte
	o.OnConversation = func(id string) error {
		var err error
		convRaw, err = writeOnceBytes(filepath.Join(dir, "conversation.json"), ConversationRecord{ConversationID: id, At: time.Now().UTC()})
		return err
	}
	res := e2e.RunOne(ctx, r.c.Target, spec, o)
	// A run that was cancelled before its verdict-affecting work ended is not a result, whatever it was graded: the last wait may
	// have been cut short, or an effect not yet read. The writes below take no context.
	if !res.Complete && ctx.Err() != nil {
		r.cut.Store(true)
		return
	}

	tr, sc := splitRun(res)
	trajRaw, err := writeJSONBytes(filepath.Join(dir, "trajectory.json"), tr)
	if err != nil {
		fail("store %s: %v", dir, err)
		return
	}
	scoresRaw, err := writeJSONBytes(filepath.Join(dir, "scores.json"), sc)
	if err != nil {
		fail("store %s: %v", dir, err)
		return
	}
	files := map[string]string{"intent.json": digest(intentRaw), "trajectory.json": digest(trajRaw), "scores.json": digest(scoresRaw)}
	if res.Record != nil {
		evidenceRaw, err := writeJSONBytes(filepath.Join(dir, evidenceFile), res.Record)
		if err != nil {
			fail("store %s: %v", dir, err)
			return
		}
		files[evidenceFile] = digest(evidenceRaw)
	}
	if convRaw != nil {
		files["conversation.json"] = digest(convRaw)
	}
	if !res.Complete && ctx.Err() != nil {
		r.cut.Store(true)
		return // cancelled while the files were written: the commit is not made
	}
	rec := AttemptRecord{Format: attemptFormat, AttemptID: intent.AttemptID, Trial: st.Trial.ID, Attempt: n, FinishedAt: time.Now().UTC(), Verdict: res.Verdict, Files: files}
	if err := writeJSON(filepath.Join(dir, "attempt.json"), rec); err != nil {
		fail("commit %s: %v", dir, err)
	}
}
