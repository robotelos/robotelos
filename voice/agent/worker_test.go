// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agent_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/livekit/protocol/livekit"

	"github.com/robotelos/robotelos/voice/agent"
	"github.com/robotelos/robotelos/voice/agent/agenttest"
)

// waitFor is generous: the coverage run on a shared CI machine is slow, and a test only waits this long when it fails.
const waitFor = 10 * time.Second

func fast() agent.Timing {
	return agent.Timing{
		Ping: 40 * time.Millisecond, PongTimeout: 150 * time.Millisecond, Status: 30 * time.Millisecond,
		Registration: 300 * time.Millisecond, Assignment: 10 * time.Second,
		RetryStep: 10 * time.Millisecond, RetryMax: 20 * time.Millisecond, Write: 2 * time.Second,
	}
}

// harness runs a worker against the fake server.
type harness struct {
	t      *testing.T
	srv    *agenttest.Server
	w      *agent.Worker
	cancel context.CancelFunc
	done   chan error
	ran    chan *agent.Job
}

func start(t *testing.T, mutate func(*agent.Options)) *harness {
	t.Helper()
	h := &harness{t: t, srv: agenttest.New(t), done: make(chan error, 1), ran: make(chan *agent.Job, 16)}
	opts := agent.Options{
		URL: h.srv.URL, APIKey: agenttest.Key, APISecret: agenttest.Secret, AgentName: "robotelos-test",
		Deployment: "d1", Version: "test/1", MaxRetry: 3, Timing: fast(),
		Run: func(ctx context.Context, j *agent.Job) error {
			h.ran <- j
			<-ctx.Done()
			return nil
		},
	}
	if mutate != nil {
		mutate(&opts)
	}
	w, err := agent.New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h.w = w
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	go func() { h.done <- w.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-h.done:
			if err != nil {
				t.Errorf("Run = %v", err)
			}
		case <-time.After(waitFor):
			t.Error("the worker did not stop")
		}
	})
	return h
}

func (h *harness) connect(id string) *agenttest.Conn {
	h.t.Helper()
	c := h.srv.Accept(waitFor)
	c.Register(id)
	return c
}

func job(id string) *livekit.Job {
	return &livekit.Job{Id: id, Type: livekit.JobType_JT_ROOM, Room: &livekit.Room{Name: "room-" + id}}
}

func (h *harness) gotJob() *agent.Job {
	h.t.Helper()
	select {
	case j := <-h.ran:
		return j
	case <-time.After(waitFor):
		h.t.Fatal("the agent did not run")
		return nil
	}
}

func (h *harness) noJob(d time.Duration) {
	h.t.Helper()
	select {
	case j := <-h.ran:
		h.t.Fatalf("the agent ran job %s, it should not have", j.Info.Id)
	case <-time.After(d):
	}
}

func TestRegistersWithItsIdentity(t *testing.T) {
	h := start(t, func(o *agent.Options) { o.WorkerToken = "cloud-token" })
	c := h.srv.Accept(waitFor)
	req := c.Register("w-1")
	if req.AgentName != "robotelos-test" || req.Deployment != "d1" || req.Version != "test/1" || req.Type != livekit.JobType_JT_ROOM {
		t.Errorf("registration = %+v", req)
	}
	if p := req.AllowedPermissions; p == nil || !p.Agent || //nolint:staticcheck // the field agents-js sets
		!p.CanPublish || !p.CanSubscribe || !p.CanPublishData || p.Hidden {
		t.Errorf("permissions = %+v", p)
	}
	if c.WorkerToken() != "cloud-token" {
		t.Errorf("worker_token = %q", c.WorkerToken())
	}
	c.Wait(waitFor, func(m *livekit.WorkerMessage) bool { return m.GetPing() != nil }) // the first heartbeat follows at once
	deadline := time.Now().Add(waitFor)
	for h.w.ID() != "w-1" || !h.w.Healthy() {
		if time.Now().After(deadline) {
			t.Fatalf("id = %q, healthy = %v", h.w.ID(), h.w.Healthy())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := h.srv.Refused(); len(got) != 0 {
		t.Errorf("the server refused the worker: %v", got)
	}
}

func TestAcceptedJobRunsAfterItsAssignment(t *testing.T) {
	h := start(t, func(o *agent.Options) {
		o.Request = func(_ context.Context, r *agent.JobRequest) error {
			r.Accept(agent.AcceptArgs{Name: "Robotelos", Metadata: `{"a":1}`, Attributes: map[string]string{"robotelos_role": "agent"}})
			return nil
		}
	})
	c := h.connect("w")
	j := job("j1")
	c.Offer(j, false)
	m := c.Wait(waitFor, agenttest.Availability("j1")).GetAvailability()
	if !m.Available || m.ParticipantIdentity != "agent-j1" || m.ParticipantName != "Robotelos" || m.ParticipantMetadata != `{"a":1}` {
		t.Errorf("answer = %+v", m)
	}
	if m.ParticipantAttributes["robotelos_role"] != "agent" || m.ParticipantAttributes[agent.AttributeAgentName] != "robotelos-test" {
		t.Errorf("attributes = %v", m.ParticipantAttributes)
	}
	h.noJob(50 * time.Millisecond) // nothing runs before LiveKit assigns the job
	c.Assign(j, "wss://assigned.example", "job-token")
	got := h.gotJob()
	if got.Token != "job-token" || got.URL != "wss://assigned.example" || got.WorkerID != "w" || got.Accepted.Identity != "agent-j1" {
		t.Errorf("job = %+v", got)
	}
	c.Wait(waitFor, agenttest.JobStatus("j1", livekit.JobStatus_JS_RUNNING))
	if h.w.ActiveJobs() != 1 {
		t.Errorf("active = %d", h.w.ActiveJobs())
	}
}

func TestJobUsesTheWorkersURLWithoutAnAssignmentURL(t *testing.T) {
	h := start(t, nil)
	c := h.connect("w")
	c.Offer(job("j1"), false)
	c.Wait(waitFor, agenttest.Availability("j1"))
	c.Assign(job("j1"), "", "tok")
	if got := h.gotJob(); got.URL != h.srv.URL {
		t.Errorf("URL = %q, want %q", got.URL, h.srv.URL)
	}
}

func TestFinishedAndFailedJobsAreReported(t *testing.T) {
	var n atomic.Int32
	h := start(t, func(o *agent.Options) {
		// The fast timings would drop the connection on a loaded runner, and the worker would then
		// report on a new connection this test does not read.
		o.Timing.PongTimeout, o.Timing.Assignment = 10*time.Second, 10*time.Second
		o.Run = func(_ context.Context, _ *agent.Job) error {
			switch n.Add(1) {
			case 1:
				return nil
			case 2:
				return errors.New("no microphone")
			}
			panic("boom")
		}
	})
	c := h.connect("w")
	for _, tc := range []struct {
		id   string
		want livekit.JobStatus
		msg  string
	}{{"ok", livekit.JobStatus_JS_SUCCESS, ""}, {"err", livekit.JobStatus_JS_FAILED, "no microphone"}, {"panic", livekit.JobStatus_JS_FAILED, "boom"}} {
		c.Offer(job(tc.id), false)
		c.Wait(waitFor, agenttest.Availability(tc.id))
		c.Assign(job(tc.id), "", "t")
		u := c.Wait(waitFor, agenttest.JobStatus(tc.id, tc.want)).GetUpdateJob()
		if tc.msg != "" && !contains(u.Error, tc.msg) {
			t.Errorf("job %s error = %q, want it to contain %q", tc.id, u.Error, tc.msg)
		}
	}
	deadline := time.Now().Add(waitFor)
	for h.w.ActiveJobs() != 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if h.w.ActiveJobs() != 0 {
		t.Errorf("active = %d after all jobs ended", h.w.ActiveJobs())
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestOffersAreRejected(t *testing.T) {
	for name, request := range map[string]func(context.Context, *agent.JobRequest) error{
		"explicit reject": func(_ context.Context, r *agent.JobRequest) error { r.Reject(); return nil },
		"request error":   func(context.Context, *agent.JobRequest) error { return errors.New("not for me") },
		"no answer":       func(context.Context, *agent.JobRequest) error { return nil },
		"panic":           func(context.Context, *agent.JobRequest) error { panic("boom") },
	} {
		t.Run(name, func(t *testing.T) {
			h := start(t, func(o *agent.Options) { o.Request = request })
			c := h.connect("w")
			c.Offer(job("j"), false)
			if a := c.Wait(waitFor, agenttest.Availability("j")).GetAvailability(); a.Available {
				t.Error("the job was accepted")
			}
			h.noJob(50 * time.Millisecond)
		})
	}
}

func TestOnlyTheFirstAnswerCounts(t *testing.T) {
	h := start(t, func(o *agent.Options) {
		o.Request = func(_ context.Context, r *agent.JobRequest) error {
			r.Accept(agent.AcceptArgs{})
			r.Reject()
			r.Accept(agent.AcceptArgs{Identity: "other"})
			return nil
		}
	})
	c := h.connect("w")
	c.Offer(job("j"), false)
	if a := c.Wait(waitFor, agenttest.Availability("j")).GetAvailability(); !a.Available || a.ParticipantIdentity != "agent-j" {
		t.Errorf("answer = %+v", a)
	}
	if _, more := c.TryWait(100*time.Millisecond, agenttest.Availability("j")); more {
		t.Error("a second answer was sent")
	}
}

func TestMaxJobsRejectsTheNext(t *testing.T) {
	h := start(t, func(o *agent.Options) { o.MaxJobs = 1 })
	c := h.connect("w")
	c.Offer(job("a"), false)
	c.Wait(waitFor, agenttest.Availability("a"))
	c.Assign(job("a"), "", "t")
	h.gotJob()
	c.Wait(waitFor, agenttest.JobStatus("a", livekit.JobStatus_JS_RUNNING))
	c.Offer(job("b"), false)
	if a := c.Wait(waitFor, agenttest.Availability("b")).GetAvailability(); a.Available {
		t.Error("a second job was accepted beyond MaxJobs")
	}
}

func TestAssignmentThatNeverComesLeavesNothingBehind(t *testing.T) {
	// The other tests wait long for an assignment, because a loaded CI machine can be slow to send it; this one needs it to expire.
	h := start(t, func(o *agent.Options) { o.Timing.Assignment = time.Second })
	c := h.connect("w")
	c.Offer(job("late"), false)
	c.Wait(waitFor, agenttest.Availability("late"))
	time.Sleep(1200 * time.Millisecond) // longer than the assignment timeout
	c.Assign(job("late"), "", "t")      // too late: unknown now
	h.noJob(100 * time.Millisecond)
	c.Offer(job("next"), false) // the worker still works
	c.Wait(waitFor, agenttest.Availability("next"))
	c.Assign(job("next"), "", "t")
	if got := h.gotJob(); got.Info.Id != "next" {
		t.Errorf("ran %s", got.Info.Id)
	}
}

func TestAssignmentForAnUnknownJobIsIgnored(t *testing.T) {
	h := start(t, nil)
	c := h.connect("w")
	c.Assign(job("nobody-asked"), "", "t")
	h.noJob(100 * time.Millisecond)
}

func TestTerminationStopsTheJob(t *testing.T) {
	stopped := make(chan struct{})
	h := start(t, func(o *agent.Options) {
		o.Run = func(ctx context.Context, _ *agent.Job) error {
			<-ctx.Done()
			close(stopped)
			return ctx.Err()
		}
	})
	c := h.connect("w")
	c.Offer(job("j"), false)
	c.Wait(waitFor, agenttest.Availability("j"))
	c.Assign(job("j"), "", "t")
	c.Wait(waitFor, agenttest.JobStatus("j", livekit.JobStatus_JS_RUNNING))
	c.Terminate("unknown") // ignored
	c.Terminate("j")
	select {
	case <-stopped:
	case <-time.After(waitFor):
		t.Fatal("the job was not stopped")
	}
	c.Wait(waitFor, agenttest.JobStatus("j", livekit.JobStatus_JS_SUCCESS)) // a stop on request is not a failure
}

func TestSilentConnectionIsReplaced(t *testing.T) {
	h := start(t, nil)
	c := h.connect("w1")
	c.IgnorePings(true)
	select {
	case <-c.Closed():
	case <-time.After(waitFor):
		t.Fatal("the worker kept a connection that stopped answering pings")
	}
	h.connect("w2") // it reconnects and registers again
}

func TestRegistrationThatNeverAnswersIsRetried(t *testing.T) {
	h := start(t, nil)
	first := h.srv.Accept(waitFor) // never answered
	select {
	case <-first.Closed():
	case <-time.After(waitFor):
		t.Fatal("the worker waited for ever for the registration answer")
	}
	h.connect("w2")
}

func TestFirstMessageMustBeTheRegistration(t *testing.T) {
	h := start(t, nil)
	c := h.srv.Accept(waitFor)
	if err := c.Send(&livekit.ServerMessage{Message: &livekit.ServerMessage_Pong{Pong: &livekit.WorkerPong{}}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.Closed():
	case <-time.After(waitFor):
		t.Fatal("the worker accepted a first message that was not a registration")
	}
	h.connect("w2")
}

func TestRunningJobsAreReportedAfterAReconnect(t *testing.T) {
	h := start(t, nil)
	c := h.connect("w1")
	c.Offer(job("j"), false)
	c.Wait(waitFor, agenttest.Availability("j"))
	c.Assign(job("j"), "", "t")
	h.gotJob()
	c.Wait(waitFor, agenttest.JobStatus("j", livekit.JobStatus_JS_RUNNING))
	c.Close()
	c2 := h.srv.Accept(waitFor)
	c2.Register("w2")
	m := c2.Wait(waitFor, agenttest.Migrate).GetMigrateJob()
	if len(m.JobIds) != 1 || m.JobIds[0] != "j" || len(m.Jobs) != 1 || m.Jobs[0].State.GetParticipantIdentity() != "agent-j" {
		t.Errorf("migrate = %+v", m)
	}
	if h.w.ActiveJobs() != 1 {
		t.Error("the job was stopped by the reconnect")
	}
}

func TestStatusUpdatesWaitForTheRegistrationButJobStatusIsHeld(t *testing.T) {
	finish := make(chan struct{})
	h := start(t, func(o *agent.Options) {
		o.Run = func(ctx context.Context, j *agent.Job) error {
			h := j
			_ = h
			select {
			case <-finish:
			case <-ctx.Done():
			}
			return nil
		}
	})
	c := h.connect("w1")
	c.Offer(job("j"), false)
	c.Wait(waitFor, agenttest.Availability("j"))
	c.Assign(job("j"), "", "t")
	c.Wait(waitFor, agenttest.JobStatus("j", livekit.JobStatus_JS_RUNNING))
	c.Close()
	deadline := time.Now().Add(waitFor)
	for h.w.Healthy() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	close(finish) // the job ends while no connection is registered
	c2 := h.srv.Accept(waitFor)
	c2.Register("w2")
	c2.Wait(waitFor, agenttest.JobStatus("j", livekit.JobStatus_JS_SUCCESS)) // delivered once registered
}

func TestRunFailsWhenTheServerCannotBeReached(t *testing.T) {
	srv := agenttest.New(t)
	w, err := agent.New(agent.Options{
		URL: srv.URL, APIKey: "wrong", APISecret: agenttest.Secret, MaxRetry: 2, Timing: fast(),
		Run: func(context.Context, *agent.Job) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- w.Run(context.Background()) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Run returned nil")
		}
	case <-time.After(waitFor):
		t.Fatal("Run did not give up")
	}
	if len(srv.Refused()) < 2 {
		t.Errorf("refusals = %v, want it to have retried", srv.Refused())
	}
}

func TestRunTwiceFails(t *testing.T) {
	h := start(t, nil)
	h.connect("w")
	if err := h.w.Run(context.Background()); !errors.Is(err, agent.ErrRunning) {
		t.Errorf("second Run = %v", err)
	}
}

func TestStatusReportsLoadAndCapacity(t *testing.T) {
	var load atomic.Value
	load.Store(0.8)
	h := start(t, func(o *agent.Options) {
		o.LoadThreshold = 0.7
		o.Load = func(context.Context, int) (float64, error) { return load.Load().(float64), nil }
	})
	c := h.connect("w")
	full := c.Wait(waitFor, agenttest.WorkerStatus(func(u *livekit.UpdateWorkerStatus) bool { return u.GetStatus() == livekit.WorkerStatus_WS_FULL })).GetUpdateWorker()
	if full.Load < 0.79 || full.Load > 0.81 {
		t.Errorf("load = %v", full.Load)
	}
	load.Store(0.1)
	c.Wait(waitFor, agenttest.WorkerStatus(func(u *livekit.UpdateWorkerStatus) bool { return u.GetStatus() == livekit.WorkerStatus_WS_AVAILABLE }))
}

func TestFailingLoadMeasurementKeepsTheWorkerRunning(t *testing.T) {
	var calls atomic.Int32
	h := start(t, func(o *agent.Options) {
		o.Load = func(context.Context, int) (float64, error) {
			if calls.Add(1) == 1 {
				return 0, errors.New("unreadable")
			}
			return 0.2, nil
		}
	})
	c := h.connect("w")
	c.Wait(waitFor, agenttest.WorkerStatus(func(u *livekit.UpdateWorkerStatus) bool { return u.Load > 0.1 }))
}

func TestDrain(t *testing.T) {
	h := start(t, func(o *agent.Options) { o.DrainTimeout = 2 * time.Second })
	c := h.connect("w")
	c.Offer(job("j"), false)
	c.Wait(waitFor, agenttest.Availability("j"))
	c.Assign(job("j"), "", "t")
	h.gotJob()
	c.Wait(waitFor, agenttest.JobStatus("j", livekit.JobStatus_JS_RUNNING))

	drained := make(chan error, 1)
	go func() { drained <- h.w.Drain(context.Background()) }()
	c.Wait(waitFor, agenttest.WorkerStatus(func(u *livekit.UpdateWorkerStatus) bool {
		return u.GetStatus() == livekit.WorkerStatus_WS_FULL && u.Load == 1
	}))
	c.Offer(job("new"), false) // a draining worker takes no new job
	if a := c.Wait(waitFor, agenttest.Availability("new")).GetAvailability(); a.Available {
		t.Error("a draining worker accepted a job")
	}
	select {
	case err := <-drained:
		t.Fatalf("Drain returned (%v) while a job runs", err)
	case <-time.After(100 * time.Millisecond):
	}
	c.Terminate("j")
	select {
	case err := <-drained:
		if err != nil {
			t.Errorf("Drain = %v", err)
		}
	case <-time.After(waitFor):
		t.Fatal("Drain did not return after the job ended")
	}
	// Status keeps being reported while draining, so the server does not take the worker for dead.
	c.Wait(waitFor, agenttest.WorkerStatus(func(u *livekit.UpdateWorkerStatus) bool { return u.GetStatus() == livekit.WorkerStatus_WS_FULL }))
}

func TestDrainTimesOut(t *testing.T) {
	h := start(t, func(o *agent.Options) { o.DrainTimeout = 100 * time.Millisecond })
	c := h.connect("w")
	c.Offer(job("j"), false)
	c.Wait(waitFor, agenttest.Availability("j"))
	c.Assign(job("j"), "", "t")
	h.gotJob()
	if err := h.w.Drain(context.Background()); err == nil {
		t.Error("Drain returned nil although a job still runs")
	}
}

func TestStoppingTheWorkerStopsItsJobs(t *testing.T) {
	stopped := make(chan struct{})
	h := start(t, func(o *agent.Options) {
		o.Run = func(ctx context.Context, _ *agent.Job) error { <-ctx.Done(); close(stopped); return nil }
	})
	c := h.connect("w")
	c.Offer(job("j"), false)
	c.Wait(waitFor, agenttest.Availability("j"))
	c.Assign(job("j"), "", "t")
	c.Wait(waitFor, agenttest.JobStatus("j", livekit.JobStatus_JS_RUNNING))
	h.cancel()
	select {
	case <-stopped:
	case <-time.After(waitFor):
		t.Fatal("the job kept running after the worker stopped")
	}
	select {
	case err := <-h.done:
		if err != nil {
			t.Errorf("Run = %v", err)
		}
		h.done <- nil
	case <-time.After(waitFor):
		t.Fatal("Run did not return")
	}
}

func TestNewValidatesItsOptions(t *testing.T) {
	ok := agent.Options{URL: "ws://x", APIKey: "k", APISecret: "s", Run: func(context.Context, *agent.Job) error { return nil }}
	if _, err := agent.New(ok); err != nil {
		t.Fatalf("valid options: %v", err)
	}
	for name, mutate := range map[string]func(*agent.Options){
		"no URL":     func(o *agent.Options) { o.URL = "" },
		"no key":     func(o *agent.Options) { o.APIKey = "" },
		"no secret":  func(o *agent.Options) { o.APISecret = "" },
		"no Run":     func(o *agent.Options) { o.Run = nil },
		"bad scheme": func(o *agent.Options) { o.URL = "ftp://x" },
		"no host":    func(o *agent.Options) { o.URL = "ws://" },
		"unparsable": func(o *agent.Options) { o.URL = "://" },
	} {
		o := ok
		mutate(&o)
		if _, err := agent.New(o); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// LiveKit may assign a job the moment the worker has answered, before the request function has even returned.
func TestAssignmentThatArrivesBeforeTheRequestFunctionReturnsStillRunsTheJob(t *testing.T) {
	h := start(t, func(o *agent.Options) {
		o.Timing.Assignment = 2 * time.Second
		o.Request = func(_ context.Context, r *agent.JobRequest) error {
			r.Accept(agent.AcceptArgs{})
			time.Sleep(300 * time.Millisecond) // the assignment comes in while the worker is still here
			return nil
		}
	})
	c := h.connect("w")
	c.Offer(job("fast"), false)
	c.Wait(waitFor, agenttest.Availability("fast"))
	c.Assign(job("fast"), "", "t")
	if got := h.gotJob(); got.Info.Id != "fast" {
		t.Errorf("ran %s", got.Info.Id)
	}
}
