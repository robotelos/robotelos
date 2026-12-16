// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/telemetry"
)

type blockedNotifyConnector struct {
	driver.Connector
	entered chan [2]string
	release chan struct{}
}

func (c blockedNotifyConnector) Connect(context.Context) (driver.Conn, error) {
	return blockedNotifyConn{entered: c.entered, release: c.release}, nil
}

type blockedNotifyConn struct {
	driver.Conn
	entered chan [2]string
	release chan struct{}
}

func (c blockedNotifyConn) Close() error { return nil }

func (c blockedNotifyConn) ExecContext(ctx context.Context, _ string, args []driver.NamedValue) (driver.Result, error) {
	select {
	case c.entered <- [2]string{args[0].Value.(string), args[1].Value.(string)}:
	default:
	}
	select {
	case <-c.release:
		return driver.RowsAffected(1), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestEphemeralBusProducerBoundsDuringBlockedSQL(t *testing.T) {
	for _, tc := range []struct {
		name string
		size int
	}{{"count", 32}, {"bytes", protocol.MaxEphemeralDataBytes - len(`{"text":""}`)}} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				block := blockedNotifyConnector{entered: make(chan [2]string, 1), release: make(chan struct{})}
				db := sql.OpenDB(block)
				defer func() { _ = db.Close() }()
				b := NewBus(db, "")
				reader := sdkmetric.NewManualReader()
				provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
				defer func() { _ = provider.Shutdown(t.Context()) }()
				b.metrics, _ = telemetry.New(provider)
				defer func() { _ = b.Close() }()
				defer close(block.release)

				frame := protocol.EphemeralFrame{
					ConversationID: "conv", Kind: protocol.EphemeralProgress, Key: "progress",
					Data: json.RawMessage(`{"text":"` + strings.Repeat("x", tc.size) + `"}`),
				}
				if err := b.Publish(t.Context(), "", frame); err != nil {
					t.Fatal(err)
				}
				time.Sleep(busFlushEvery)
				synctest.Wait()
				select {
				case <-block.entered:
				default:
					t.Fatal("notification SQL did not start")
				}
				const published = 2001
				for i := 1; i < published; i++ {
					if err := b.Publish(t.Context(), "", frame); err != nil {
						t.Fatalf("best-effort publication on overflow: %v", err)
					}
				}
				b.outMu.Lock()
				queued, frames, bytes := len(b.out), b.outFrames, b.outBytes
				var sampleBytes int
				if queued > 0 {
					sampleBytes = b.out[0].bytes()
				}
				b.outMu.Unlock()
				if frames != queued+1 || bytes != frames*sampleBytes {
					t.Fatalf("queued %d, charged %d frames and %d bytes, want the in-flight frame charged", queued, frames, bytes)
				}
				t.Logf("%d admitted frames using %d payload and channel bytes, with SQL blocked", frames, bytes)
				if frames > busMaxFrames || bytes > busMaxBytes || frames == published {
					t.Fatalf("blocked SQL retained %d frames and %d bytes", frames, bytes)
				}
				dropped := busOverflowMetric(t, reader)
				if dropped != int64(published-frames) {
					t.Fatalf("reported %d overflow drops, want %d", dropped, published-frames)
				}
			})
		})
	}
}

func TestClosedEphemeralBusRejectsNewPublications(t *testing.T) {
	block := blockedNotifyConnector{entered: make(chan [2]string, 1), release: make(chan struct{})}
	close(block.release)
	db := sql.OpenDB(block)
	defer func() { _ = db.Close() }()
	b := NewBus(db, "")
	defer func() { _ = b.Close() }()
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	err := b.Publish(t.Context(), "", protocol.EphemeralFrame{ConversationID: "conv", Kind: protocol.EphemeralProgress, Key: "progress"})
	if !errors.Is(err, errBusClosed) {
		t.Fatalf("publication after Close: %v", err)
	}
}

func TestEphemeralBusFlushesInAdmissionOrderWithBoundedStatements(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		block := blockedNotifyConnector{entered: make(chan [2]string, 16), release: make(chan struct{})}
		close(block.release)
		db := sql.OpenDB(block)
		defer func() { _ = db.Close() }()
		b := NewBus(db, "")
		defer func() { _ = b.Close() }()

		const total = 2*busBatchSize + 7
		for i := range total {
			frame := protocol.EphemeralFrame{
				ConversationID: "conv", Kind: protocol.EphemeralProgress, Key: fmt.Sprintf("frame-%03d", i),
			}
			if err := b.Publish(t.Context(), "", frame); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(3 * busFlushEvery)
		synctest.Wait()
		if err := b.Close(); err != nil {
			t.Fatal(err)
		}
		close(block.entered)

		seen := 0
		for call := range block.entered {
			count := strings.Count(call[0], `","`) + 1
			if count > busBatchSize {
				t.Fatalf("one statement carried %d frames, want at most %d", count, busBatchSize)
			}
			rest := call[1]
			for range count {
				key := fmt.Sprintf("frame-%03d", seen)
				_, after, ok := strings.Cut(rest, key)
				if !ok {
					t.Fatalf("frame %q missing or out of order", key)
				}
				rest = after
				seen++
			}
		}
		if seen != total {
			t.Fatalf("flushed %d frames, want %d", seen, total)
		}
		if b.outFrames != 0 || b.outBytes != 0 {
			t.Fatalf("after drain, frames=%d bytes=%d", b.outFrames, b.outBytes)
		}
	})
}

func busOverflowMetric(t *testing.T, reader *sdkmetric.ManualReader) int64 {
	t.Helper()
	var report metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &report); err != nil {
		t.Fatal(err)
	}
	for _, scope := range report.ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name != "robotelos.ephemeral.bus.dropped" {
				continue
			}
			for _, point := range m.Data.(metricdata.Sum[int64]).DataPoints {
				if reason, ok := point.Attributes.Value(telemetry.KeyReason); ok && reason.AsString() == "overflow" {
					return point.Value
				}
			}
		}
	}
	t.Fatal("overflow metric missing")
	return 0
}

func TestEphemeralBusCloseUsesOneDrainDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		block := blockedNotifyConnector{entered: make(chan [2]string, 16), release: make(chan struct{})}
		db := sql.OpenDB(block)
		defer func() { _ = db.Close() }()
		b := NewBus(db, "")
		defer func() { _ = b.Close() }()
		frame := protocol.EphemeralFrame{ConversationID: "conv", Kind: protocol.EphemeralProgress, Key: "progress"}
		for range 3 * busBatchSize {
			if err := b.Publish(t.Context(), "", frame); err != nil {
				t.Fatal(err)
			}
		}

		// Hold the first batch in SQL, leaving two batches to drain.
		time.Sleep(busFlushEvery)
		synctest.Wait()
		if len(block.entered) != 1 {
			t.Fatal("first SQL batch is not blocked")
		}
		start := time.Now()
		if err := b.Close(); err != nil {
			t.Fatal(err)
		}
		if elapsed := time.Since(start); elapsed != busIOTimeout {
			t.Fatalf("close waited %v, want one drain budget of %v", elapsed, busIOTimeout)
		}
		if len(block.entered) != 2 || b.outFrames != 0 || b.outBytes != 0 {
			t.Fatalf("close left calls=%d, frames=%d, bytes=%d", len(block.entered), b.outFrames, b.outBytes)
		}
	})
}

// doneNotifyConnector records the done signal of each statement's context and
// holds the statement until that context ends.
type doneNotifyConnector struct {
	driver.Connector
	done chan (<-chan struct{})
}

func (c doneNotifyConnector) Connect(context.Context) (driver.Conn, error) {
	return doneNotifyConn(c), nil
}

type doneNotifyConn struct {
	driver.Connector
	done chan (<-chan struct{})
}

func (c doneNotifyConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("not supported")
}
func (c doneNotifyConn) Begin() (driver.Tx, error) { return nil, errors.New("not supported") }
func (c doneNotifyConn) Close() error              { return nil }

func (c doneNotifyConn) ExecContext(ctx context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	c.done <- ctx.Done()
	<-ctx.Done()
	return nil, ctx.Err()
}

// A statement in the drain must end on the drain's own deadline, not on a
// second timer with the same deadline: when that timer fired first, the drain
// loop still saw its context live and started another batch (issue 431).
// Every other flush stays bounded by busIOTimeout.
func TestEphemeralBusFlushDeadline(t *testing.T) {
	for _, tc := range []struct {
		name       string
		parent     time.Duration // 0: no deadline
		sameSignal bool
	}{
		{"drain deadline is the statement deadline", busIOTimeout, true},
		{"no deadline is bounded", 0, false},
		{"a longer deadline is bounded", time.Hour, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				conn := doneNotifyConnector{done: make(chan (<-chan struct{}), 1)}
				db := sql.OpenDB(conn)
				defer func() { _ = db.Close() }()
				b := NewBus(db, "")
				defer func() { _ = b.Close() }()
				if err := b.Publish(t.Context(), "", protocol.EphemeralFrame{ConversationID: "conv", Kind: protocol.EphemeralProgress, Key: "progress"}); err != nil {
					t.Fatal(err)
				}
				ctx := context.Background()
				if tc.parent != 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tc.parent)
					defer cancel()
				}
				start := time.Now()
				if !b.flush(ctx) {
					t.Fatal("flush sent nothing")
				}
				if elapsed := time.Since(start); elapsed != busIOTimeout {
					t.Fatalf("statement ran %v, want %v", elapsed, busIOTimeout)
				}
				if got := <-conn.done; tc.sameSignal && got != ctx.Done() {
					t.Fatal("statement has its own timer instead of the drain deadline")
				}
			})
		})
	}
}
