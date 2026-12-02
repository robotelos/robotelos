// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package agenttest is a fake of the LiveKit server's worker endpoint (the WebSocket at /agent)
// for the tests of package agent. It checks the worker's token, lets the test play the
// server's part (registration answer, job offers, assignments, terminations, silence, closed
// connections) and records what the worker sends.
package agenttest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/livekit"
	"google.golang.org/protobuf/proto"
)

// Key and Secret are the credentials the fake accepts.
const (
	Key    = "devkey"
	Secret = "secret-secret-secret-secret-secret"
)

// Server is the fake. URL is its address (http://…); the worker connects to URL/agent.
type Server struct {
	URL string

	t     testing.TB
	srv   *httptest.Server
	conns chan *Conn

	mu       sync.Mutex
	rejected []string // reasons a connection was refused
}

// New starts a fake server that stops with the test.
func New(tb testing.TB) *Server {
	tb.Helper()
	s := &Server{t: tb, conns: make(chan *Conn, 32)}
	s.srv = httptest.NewServer(http.HandlerFunc(s.handle))
	s.URL = s.srv.URL
	tb.Cleanup(s.srv.Close)
	return s
}

// Refused lists why connections were refused (a wrong path or token).
func (s *Server) Refused() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.rejected...)
}

func (s *Server) refuse(w http.ResponseWriter, why string) {
	s.mu.Lock()
	s.rejected = append(s.rejected, why)
	s.mu.Unlock()
	http.Error(w, why, http.StatusUnauthorized)
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/agent" {
		s.refuse(w, "path "+r.URL.Path)
		return
	}
	raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	v, err := auth.ParseAPIToken(raw)
	if err != nil || v.APIKey() != Key {
		s.refuse(w, "token")
		return
	}
	_, grants, err := v.Verify(Secret)
	if err != nil || grants.Video == nil || !grants.Video.Agent {
		s.refuse(w, "grant")
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(4 << 20)
	c := &Conn{t: s.t, ws: ws, query: r.URL.Query().Get("worker_token"), in: make(chan *livekit.WorkerMessage, 1024), closed: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	s.conns <- c
	c.readLoop(ctx)
	close(c.closed)
}

// Accept waits for the next connection of a worker.
func (s *Server) Accept(timeout time.Duration) *Conn {
	s.t.Helper()
	select {
	case c := <-s.conns:
		return c
	case <-time.After(timeout):
		s.t.Fatalf("agenttest: no worker connected within %v", timeout)
		return nil
	}
}

// Conn is one worker connection, seen from the server.
type Conn struct {
	t      testing.TB
	ws     *websocket.Conn
	query  string
	in     chan *livekit.WorkerMessage
	closed chan struct{}
	cancel context.CancelFunc

	mu          sync.Mutex
	ignorePings bool
}

// WorkerToken is the worker_token query parameter of the connection.
func (c *Conn) WorkerToken() string { return c.query }

// IgnorePings makes the server stop answering pings, like a connection that went silent.
func (c *Conn) IgnorePings(v bool) {
	c.mu.Lock()
	c.ignorePings = v
	c.mu.Unlock()
}

func (c *Conn) readLoop(ctx context.Context) {
	for {
		_, data, err := c.ws.Read(ctx)
		if err != nil {
			return
		}
		var m livekit.WorkerMessage
		if proto.Unmarshal(data, &m) != nil {
			continue
		}
		if p, ok := m.Message.(*livekit.WorkerMessage_Ping); ok {
			c.mu.Lock()
			ignore := c.ignorePings
			c.mu.Unlock()
			if !ignore {
				_ = c.Send(&livekit.ServerMessage{Message: &livekit.ServerMessage_Pong{Pong: &livekit.WorkerPong{LastTimestamp: p.Ping.Timestamp, Timestamp: time.Now().UnixMilli()}}})
			}
		}
		select {
		case c.in <- &m:
		default:
		}
	}
}

// Send sends a message to the worker.
func (c *Conn) Send(m *livekit.ServerMessage) error {
	b, err := proto.Marshal(m)
	if err != nil {
		return fmt.Errorf("agenttest: encode a message: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return c.ws.Write(ctx, websocket.MessageBinary, b)
}

// Register waits for the worker's registration and answers it. It returns the request.
func (c *Conn) Register(workerID string) *livekit.RegisterWorkerRequest {
	c.t.Helper()
	m := c.Wait(5*time.Second, func(m *livekit.WorkerMessage) bool { _, ok := m.Message.(*livekit.WorkerMessage_Register); return ok })
	req := m.GetRegister()
	if err := c.Send(&livekit.ServerMessage{Message: &livekit.ServerMessage_Register{Register: &livekit.RegisterWorkerResponse{WorkerId: workerID, ServerInfo: &livekit.ServerInfo{Version: "fake"}}}}); err != nil {
		c.t.Fatalf("agenttest: answer the registration: %v", err)
	}
	return req
}

// Wait returns the next message the worker sent that satisfies pred; it fails the test on timeout.
func (c *Conn) Wait(timeout time.Duration, pred func(*livekit.WorkerMessage) bool) *livekit.WorkerMessage {
	c.t.Helper()
	m, ok := c.TryWait(timeout, pred)
	if !ok {
		c.t.Fatalf("agenttest: no matching message from the worker within %v", timeout)
	}
	return m
}

// TryWait is Wait without failing: it reports whether a message arrived.
func (c *Conn) TryWait(timeout time.Duration, pred func(*livekit.WorkerMessage) bool) (*livekit.WorkerMessage, bool) {
	deadline := time.After(timeout)
	for {
		select {
		case m := <-c.in:
			if pred(m) {
				return m, true
			}
		case <-deadline:
			return nil, false
		case <-c.closed:
			select {
			case m := <-c.in:
				if pred(m) {
					return m, true
				}
				continue
			default:
				return nil, false
			}
		}
	}
}

// Offer offers a job to the worker.
func (c *Conn) Offer(job *livekit.Job, resuming bool) {
	c.t.Helper()
	if err := c.Send(&livekit.ServerMessage{Message: &livekit.ServerMessage_Availability{Availability: &livekit.AvailabilityRequest{Job: job, Resuming: resuming}}}); err != nil {
		c.t.Fatalf("agenttest: offer: %v", err)
	}
}

// Assign assigns the job to the worker with the token to join its room.
func (c *Conn) Assign(job *livekit.Job, url, token string) {
	c.t.Helper()
	a := &livekit.JobAssignment{Job: job, Token: token}
	if url != "" {
		a.Url = &url
	}
	if err := c.Send(&livekit.ServerMessage{Message: &livekit.ServerMessage_Assignment{Assignment: a}}); err != nil {
		c.t.Fatalf("agenttest: assign: %v", err)
	}
}

// Terminate tells the worker to stop the job.
func (c *Conn) Terminate(jobID string) {
	c.t.Helper()
	if err := c.Send(&livekit.ServerMessage{Message: &livekit.ServerMessage_Termination{Termination: &livekit.JobTermination{JobId: jobID}}}); err != nil {
		c.t.Fatalf("agenttest: terminate: %v", err)
	}
}

// Close drops the connection without a goodbye.
func (c *Conn) Close() {
	c.cancel()
	_ = c.ws.CloseNow()
}

// Closed is closed when the connection has ended.
func (c *Conn) Closed() <-chan struct{} { return c.closed }

// Matchers for Wait.

// Availability matches an answer to an offer.
func Availability(jobID string) func(*livekit.WorkerMessage) bool {
	return func(m *livekit.WorkerMessage) bool {
		a := m.GetAvailability()
		return a != nil && a.JobId == jobID
	}
}

// JobStatus matches a status update of a job.
func JobStatus(jobID string, st livekit.JobStatus) func(*livekit.WorkerMessage) bool {
	return func(m *livekit.WorkerMessage) bool {
		u := m.GetUpdateJob()
		return u != nil && u.JobId == jobID && u.Status == st
	}
}

// WorkerStatus matches a status report of the worker.
func WorkerStatus(pred func(*livekit.UpdateWorkerStatus) bool) func(*livekit.WorkerMessage) bool {
	return func(m *livekit.WorkerMessage) bool {
		u := m.GetUpdateWorker()
		return u != nil && pred(u)
	}
}

// Migrate matches the report of running jobs after a reconnect.
func Migrate(m *livekit.WorkerMessage) bool { return m.GetMigrateJob() != nil }

// Any matches every message.
func Any(*livekit.WorkerMessage) bool { return true }
