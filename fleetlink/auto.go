// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetlink

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
)

// Candidate is one transport, in order of preference.
type Candidate struct {
	Name   string
	Client fleetv1.FleetSyncClient
	// Closer releases the transport's connection, if it has one.
	Closer io.Closer
}

// AutoOptions tunes the failover.
type AutoOptions struct {
	// ProbeTimeout bounds the cheap call that checks a transport before it is used (default 5 s).
	ProbeTimeout time.Duration
	// RetryPreferredEvery is how long the agent stays on a fallback before it tries the
	// preferred transport again (default 5 min).
	RetryPreferredEvery time.Duration
	// OnSwitch, if set, is called when the transport in use changes, with the cause when it was a
	// failure. The very first choice is not a switch.
	OnSwitch func(from, to string, cause error)
}

// Auto is a FleetSyncClient over several transports. It uses the first that works, moves to the
// next when one is unavailable, and tries the preferred one again after a while. It moves on only
// for unavailability: an answer, such as an authentication failure, is returned as it is, because
// another transport would give the same answer.
type Auto struct {
	cands []Candidate
	opts  AutoOptions

	mu         sync.Mutex
	active     int
	verified   []bool
	switchedAt time.Time
}

var _ fleetv1.FleetSyncClient = (*Auto)(nil)

// NewAuto returns an Auto over the candidates, most preferred first.
func NewAuto(cands []Candidate, opts AutoOptions) (*Auto, error) {
	if len(cands) == 0 {
		return nil, errors.New("at least one transport is required")
	}
	if opts.ProbeTimeout <= 0 {
		opts.ProbeTimeout = 5 * time.Second
	}
	if opts.RetryPreferredEvery <= 0 {
		opts.RetryPreferredEvery = 5 * time.Minute
	}
	return &Auto{cands: cands, opts: opts, verified: make([]bool, len(cands))}, nil
}

// Active names the transport that served the last call.
func (a *Auto) Active() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cands[a.active].Name
}

// Close closes every transport.
func (a *Auto) Close() error {
	var errs []error
	for _, c := range a.cands {
		if c.Closer != nil {
			errs = append(errs, c.Closer.Close())
		}
	}
	return errors.Join(errs...)
}

// unavailable says whether a failure means the transport itself does not work.
func unavailable(err error) bool {
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded:
		return true
	}
	return false
}

// order lists the candidates to try: the active one first, then the others in preference order;
// or, once the retry interval has passed, all in preference order, so that the preferred one is
// tried again.
func (a *Auto) order() []int {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]int, 0, len(a.cands))
	if a.active > 0 && time.Since(a.switchedAt) >= a.opts.RetryPreferredEvery {
		for i := range a.cands {
			out = append(out, i)
		}
		return out
	}
	out = append(out, a.active)
	for i := range a.cands {
		if i != a.active {
			out = append(out, i)
		}
	}
	return out
}

func (a *Auto) isVerified(i int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.verified[i]
}

func (a *Auto) setVerified(i int, ok bool) {
	a.mu.Lock()
	a.verified[i] = ok
	a.mu.Unlock()
}

func (a *Auto) use(i int, cause error) {
	a.mu.Lock()
	from := a.cands[a.active].Name
	changed := a.active != i
	if changed {
		a.active, a.switchedAt = i, time.Now()
	} else if i == 0 {
		a.switchedAt = time.Now()
	}
	a.mu.Unlock()
	if changed && a.opts.OnSwitch != nil {
		a.opts.OnSwitch(from, a.cands[i].Name, cause)
	}
}

// probe makes one cheap call that a working transport answers at once.
func (a *Auto) probe(ctx context.Context, i int) error {
	ctx, cancel := context.WithTimeout(ctx, a.opts.ProbeTimeout)
	defer cancel()
	_, err := a.cands[i].Client.WaitRevision(ctx, &fleetv1.WaitRevisionRequest{After: 1 << 60, MaxWaitMs: 1})
	return err
}

// do runs one operation on the first transport that works.
func (a *Auto) do(ctx context.Context, fn func(fleetv1.FleetSyncClient) error) error {
	lastErr := status.Error(codes.Unavailable, "no transport to the coordinator works")
	for _, i := range a.order() {
		if ctx.Err() != nil {
			return status.FromContextError(ctx.Err()).Err()
		}
		if !a.isVerified(i) {
			if err := a.probe(ctx, i); err != nil {
				if unavailable(err) {
					lastErr = err
					continue
				}
				// The transport works and the coordinator answered with a refusal: that is the answer.
				return err
			}
			a.setVerified(i, true)
		}
		err := fn(a.cands[i].Client)
		if unavailable(err) && ctx.Err() == nil {
			a.setVerified(i, false)
			lastErr = err
			continue
		}
		a.use(i, lastErr)
		return err
	}
	return lastErr
}

// WaitRevision implements fleetv1.FleetSyncClient.
func (a *Auto) WaitRevision(ctx context.Context, in *fleetv1.WaitRevisionRequest, opts ...grpc.CallOption) (out *fleetv1.WaitRevisionResponse, err error) {
	err = a.do(ctx, func(c fleetv1.FleetSyncClient) (e error) { out, e = c.WaitRevision(ctx, in, opts...); return e })
	return out, err
}

// GetSnapshot implements fleetv1.FleetSyncClient.
func (a *Auto) GetSnapshot(ctx context.Context, in *fleetv1.GetSnapshotRequest, opts ...grpc.CallOption) (out *fleetv1.Snapshot, err error) {
	err = a.do(ctx, func(c fleetv1.FleetSyncClient) (e error) { out, e = c.GetSnapshot(ctx, in, opts...); return e })
	return out, err
}

// ReportStatus implements fleetv1.FleetSyncClient.
func (a *Auto) ReportStatus(ctx context.Context, in *fleetv1.ReportStatusRequest, opts ...grpc.CallOption) (out *fleetv1.ReportStatusResponse, err error) {
	err = a.do(ctx, func(c fleetv1.FleetSyncClient) (e error) { out, e = c.ReportStatus(ctx, in, opts...); return e })
	return out, err
}

// GetUsageLimits implements fleetv1.FleetSyncClient.
func (a *Auto) GetUsageLimits(ctx context.Context, in *fleetv1.GetUsageLimitsRequest, opts ...grpc.CallOption) (out *fleetv1.UsageLimits, err error) {
	err = a.do(ctx, func(c fleetv1.FleetSyncClient) (e error) { out, e = c.GetUsageLimits(ctx, in, opts...); return e })
	return out, err
}

// ReportUsage implements fleetv1.FleetSyncClient.
func (a *Auto) ReportUsage(ctx context.Context, in *fleetv1.ReportUsageRequest, opts ...grpc.CallOption) (out *fleetv1.ReportUsageResponse, err error) {
	err = a.do(ctx, func(c fleetv1.FleetSyncClient) (e error) { out, e = c.ReportUsage(ctx, in, opts...); return e })
	return out, err
}

// ReportPools implements fleetv1.FleetSyncClient.
func (a *Auto) ReportPools(ctx context.Context, in *fleetv1.ReportPoolsRequest, opts ...grpc.CallOption) (out *fleetv1.ReportPoolsResponse, err error) {
	err = a.do(ctx, func(c fleetv1.FleetSyncClient) (e error) { out, e = c.ReportPools(ctx, in, opts...); return e })
	return out, err
}

// ReportSecrets implements fleetv1.FleetSyncClient.
func (a *Auto) ReportSecrets(ctx context.Context, in *fleetv1.ReportSecretsRequest, opts ...grpc.CallOption) (out *fleetv1.ReportSecretsResponse, err error) {
	err = a.do(ctx, func(c fleetv1.FleetSyncClient) (e error) { out, e = c.ReportSecrets(ctx, in, opts...); return e })
	return out, err
}
