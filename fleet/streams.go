// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"

	"google.golang.org/grpc"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
)

// ErrNoStream means the transport in use cannot hold a stream. The caller falls back to the
// long poll (WaitRevision) and to unary reports, which every transport carries.
var ErrNoStream = errors.New("this transport has no stream")

// WatchEvent is one announcement of the revision stream.
type WatchEvent struct {
	Revision int64
	// Bookmark is true when nothing changed and the event only says that the stream is alive.
	Bookmark bool
}

// WatchStream is a stream of revision changes. Next blocks until the next event.
type WatchStream interface {
	Next() (WatchEvent, error)
	Close() error
}

// Watcher is implemented by a Control that can hold a stream of revision changes (ADR 0015). The
// agent uses it in place of the long poll when it can, and falls back to the long poll when Watch
// returns ErrNoStream or fails.
type Watcher interface {
	Watch(ctx context.Context, after int64) (WatchStream, error)
}

// ObservedObject is the observed state of one thing, as the Observe stream carries it. Kind
// "release": Name is "<account>/<agent>/<environment>". Kind "pool": Name is the pool id.
type ObservedObject struct {
	Kind          string
	Name          string
	Generation    int64
	Phase         string
	Digest        string
	Message       string
	ReadyReplicas int
	Conditions    json.RawMessage
	// CandidateDigest and CandidatePercent: for a release, the split the fleet applied.
	CandidateDigest  string
	CandidatePercent int
	// EffectiveRevision and CandidateEffectiveRevision: for a release, the revisions the runtime confirmed it stored.
	EffectiveRevision          string
	CandidateEffectiveRevision string
}

// ObserveSession is one run of the Observe stream. Every change has a sequence number that rises
// within the session; Acked is the newest the control plane has applied.
type ObserveSession interface {
	// SendState sends everything the fleet observes now; it replaces the fleet's set.
	SendState(seq int64, objects []ObservedObject) error
	SendUpsert(seq int64, object ObservedObject) error
	SendDelete(seq int64, kind, name string) error
	// SendHeartbeat says the agent is alive while nothing changed.
	SendHeartbeat() error
	Acked() int64
	// Done is closed when the stream has ended, and Err then says why.
	Done() <-chan struct{}
	Err() error
	Close() error
}

// Observer is implemented by a Control that can hold the Observe stream.
type Observer interface {
	Observe(ctx context.Context, epoch, agentVersion string) (ObserveSession, error)
}

// Watch implements Watcher over gRPC.
func (g *GRPCControl) Watch(ctx context.Context, after int64) (WatchStream, error) {
	if g.watch == nil {
		return nil, ErrNoStream
	}
	ctx, cancel := context.WithCancel(ctx)
	st, err := g.watch.Watch(ctx, &fleetv1.WatchRequest{After: after})
	if err != nil {
		cancel()
		return nil, fmt.Errorf("open the revision stream: %w", err)
	}
	return &grpcWatch{st: st, cancel: cancel}, nil
}

type grpcWatch struct {
	st     grpc.ServerStreamingClient[fleetv1.WatchEvent]
	cancel context.CancelFunc
}

func (w *grpcWatch) Next() (WatchEvent, error) {
	ev, err := w.st.Recv()
	if err != nil {
		return WatchEvent{}, err //nolint:wrapcheck // the status is the caller's to inspect
	}
	return WatchEvent{Revision: ev.GetRevision(), Bookmark: ev.GetBookmark()}, nil
}

func (w *grpcWatch) Close() error { w.cancel(); return nil }

// Observe implements Observer over gRPC. It sends the hello and returns the session.
func (g *GRPCControl) Observe(ctx context.Context, epoch, agentVersion string) (ObserveSession, error) {
	if g.observe == nil {
		return nil, ErrNoStream
	}
	ctx, cancel := context.WithCancel(ctx)
	st, err := g.observe.Observe(ctx)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("open the observe stream: %w", err)
	}
	s := &grpcObserve{st: st, cancel: cancel, done: make(chan struct{})}
	if err := s.send(&fleetv1.ObserveRequest{Message: &fleetv1.ObserveRequest_Hello{Hello: &fleetv1.ObserveHello{Epoch: epoch, AgentVersion: agentVersion}}}); err != nil {
		cancel()
		return nil, err
	}
	go s.readAcks()
	return s, nil
}

type grpcObserve struct {
	st     grpc.BidiStreamingClient[fleetv1.ObserveRequest, fleetv1.ObserveResponse]
	cancel context.CancelFunc
	sendMu sync.Mutex
	acked  atomic.Int64
	done   chan struct{}
	errMu  sync.Mutex
	err    error
}

func (s *grpcObserve) send(m *fleetv1.ObserveRequest) error {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if err := s.st.Send(m); err != nil {
		if errors.Is(err, io.EOF) { // the server ended the stream: its status is on Recv
			<-s.done
			if e := s.Err(); e != nil {
				return e
			}
		}
		return fmt.Errorf("send on the observe stream: %w", err)
	}
	return nil
}

func (s *grpcObserve) readAcks() {
	defer close(s.done)
	for {
		r, err := s.st.Recv()
		if err != nil {
			s.errMu.Lock()
			s.err = err
			s.errMu.Unlock()
			return
		}
		s.acked.Store(r.GetAckedSeq())
	}
}

func (s *grpcObserve) SendState(seq int64, objects []ObservedObject) error {
	st := &fleetv1.ObserveState{Seq: seq}
	for _, o := range objects {
		st.Objects = append(st.Objects, objectToProto(o))
	}
	return s.send(&fleetv1.ObserveRequest{Message: &fleetv1.ObserveRequest_StateOfWorld{StateOfWorld: st}})
}

func (s *grpcObserve) SendUpsert(seq int64, o ObservedObject) error {
	return s.send(&fleetv1.ObserveRequest{Message: &fleetv1.ObserveRequest_Upsert{Upsert: &fleetv1.ObserveUpsert{Seq: seq, Object: objectToProto(o)}}})
}

func (s *grpcObserve) SendDelete(seq int64, kind, name string) error {
	return s.send(&fleetv1.ObserveRequest{Message: &fleetv1.ObserveRequest_Delete{Delete: &fleetv1.ObserveDelete{Seq: seq, Kind: kind, Name: name}}})
}

func (s *grpcObserve) SendHeartbeat() error {
	return s.send(&fleetv1.ObserveRequest{Message: &fleetv1.ObserveRequest_Heartbeat{Heartbeat: &fleetv1.ObserveHeartbeat{}}})
}

func (s *grpcObserve) Acked() int64          { return s.acked.Load() }
func (s *grpcObserve) Done() <-chan struct{} { return s.done }

func (s *grpcObserve) Err() error {
	s.errMu.Lock()
	defer s.errMu.Unlock()
	return s.err
}

func (s *grpcObserve) Close() error {
	s.sendMu.Lock()
	_ = s.st.CloseSend()
	s.sendMu.Unlock()
	s.cancel()
	return nil
}

func objectToProto(o ObservedObject) *fleetv1.ObservedObject {
	return &fleetv1.ObservedObject{
		Kind: o.Kind, Name: o.Name, Generation: o.Generation, Phase: o.Phase, Digest: o.Digest,
		Message: o.Message, ReadyReplicas: int32(o.ReadyReplicas), ConditionsJson: o.Conditions,
		CandidateDigest: o.CandidateDigest, CandidatePercent: int32(o.CandidatePercent),
		EffectiveRevision: o.EffectiveRevision, CandidateEffectiveRevision: o.CandidateEffectiveRevision,
	}
}
