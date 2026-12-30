// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"database/sql"
	"slices"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// When what the engine offers cannot be read, the interpreter is shown the list the agent was given, and the turn goes on.
func TestATurnGoesOnWhenTheOfferCannotBeRead(t *testing.T) {
	db, err := sql.Open("pgx", "postgres://nobody@127.0.0.1:1/none")
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	a := &Agent{DB: db, Capabilities: []string{"reminder.create"}}
	if got := a.offered(t.Context()); !slices.Equal(got, a.Capabilities) {
		t.Errorf("the interpreter is shown %v, want %v", got, a.Capabilities)
	}
}
