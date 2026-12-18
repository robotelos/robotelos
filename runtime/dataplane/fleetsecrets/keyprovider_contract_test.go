// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsecrets_test

import (
	"bytes"
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/fleetsecrets"
	"github.com/robotelos/robotelos/runtime/dataplane/fleetsecrets/keyprovidertest"
)

func fileProvider(t *testing.T) *fleetsecrets.FileKeyProvider {
	t.Helper()
	p, err := fleetsecrets.NewFileKeyProviderFromKey(bytes.Repeat([]byte{7}, 32), "test")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// The file provider has no backend to lose, so it runs without an outage hook.
func TestFileKeyProviderMeetsTheContract(t *testing.T) {
	keyprovidertest.Run(t, func(t *testing.T) (fleetsecrets.KeyProvider, keyprovidertest.Outage) {
		t.Helper()
		return fileProvider(t), nil
	})
}

// outageProvider wraps a provider and fails like a key service that is down while the outage is on. It lets the
// suite's outage and error-text cases run.
type outageProvider struct {
	fleetsecrets.KeyProvider
	down atomic.Bool
}

func (o *outageProvider) err() error {
	return &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
}

func (o *outageProvider) Wrap(ctx context.Context, account string, dek []byte) ([]byte, string, int, error) {
	if o.down.Load() {
		return nil, "", 0, o.err()
	}
	return o.KeyProvider.Wrap(ctx, account, dek)
}

func (o *outageProvider) Unwrap(ctx context.Context, account, id string, ver int, wrapped []byte) ([]byte, error) {
	if o.down.Load() {
		return nil, o.err()
	}
	return o.KeyProvider.Unwrap(ctx, account, id, ver, wrapped)
}

func TestContractSuiteRunsItsOutageCases(t *testing.T) {
	keyprovidertest.Run(t, func(t *testing.T) (fleetsecrets.KeyProvider, keyprovidertest.Outage) {
		t.Helper()
		o := &outageProvider{KeyProvider: fileProvider(t)}
		return o, func(on bool) { o.down.Store(on) }
	})
}
