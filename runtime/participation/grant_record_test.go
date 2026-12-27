// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
)

// The request that Call.Reserve stores for an entry. The mapping from a grant has to give the same one, field for field.
var storedForEntry = participationstore.Request{
	ID: "one", Principal: "principal-secret", Other: "13:tenant-secret:other-secret", Agent: "agent", Audience: "both people",
	Grant: "grant-secret", ConsentRevision: 2, Permission: time.Hour, Provider: "media", Resource: "rbt-test-one",
}

func TestCallReserveStoresTheRequestOfItsEntry(t *testing.T) {
	owned(t, func(w *world) {
		w.reserve("one")
		w.store.mu.Lock()
		defer w.store.mu.Unlock()
		if got := w.store.find("one").request; got != storedForEntry {
			w.t.Errorf("got  %+v\nwant %+v", got, storedForEntry)
		}
	})
}
