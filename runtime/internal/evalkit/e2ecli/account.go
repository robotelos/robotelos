// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/personas"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

// accountPrefix starts a --persona entry that names a persona of the account instead of a file: account:<name>.
const accountPrefix = "account:"

// flagAccount names the account the persona of an account:<name> entry is read from; empty: the active account of the login.
const flagAccount = "account"

// ErrAccountUsage marks an error of an AccountLister that the person at the command line can fix (no login, no such account, no right to
// read its personas). Run reports it as a usage error. Any other error of the lister is an error of the run.
var ErrAccountUsage = errors.New("cannot read the personas of the account")

// AccountLookup is what an AccountLister answers.
type AccountLookup struct {
	// AccountID is the account the personas were read from: the one that was named, or the active account of the login.
	AccountID string
	// Matches is, by name asked for, the personas the server returned for that name as its query. The server matches a part of the name or
	// of the description, so the caller picks the exact name.
	Matches map[string][]*controlplanev1.Persona
}

// AccountLister reads the personas an account:<name> entry may mean, once for all names, with the credentials of the login of the
// command line. account is --account (empty: the active account). It returns every page of the server's answer for each name. Only
// robotelos test run has one: Config.AccountPersonas is nil in a program without a login.
type AccountLister func(ctx context.Context, account string, names []string) (AccountLookup, error)

// lookupFailed is a failure of the lister that is not a usage error: the account could not be read.
type lookupFailed struct{ err error }

func (e *lookupFailed) Error() string { return e.err.Error() }
func (e *lookupFailed) Unwrap() error { return e.err }

func isAccountEntry(entry string) bool { return strings.HasPrefix(entry, accountPrefix) }

func accountName(entry string) string { return strings.TrimPrefix(entry, accountPrefix) }

// personaKey says which persona a record of a job (--persona without a list) is, as the entry of --persona would: the absolute path of a
// file, account:<name>, or empty. A record of a job of an older version has no source and a path, which is a file. The path of an
// account record is not read.
func personaKey(p trials.Persona) string {
	if p.Source == trials.SourceAccount {
		return accountPrefix + p.Name
	}
	return p.Path
}

// matrixKey is personaKey for a persona of a matrix, whose empty key is as-written.
func matrixKey(m trials.MatrixPersona) string {
	if m.Source == trials.SourceAccount {
		return accountPrefix + m.Name
	}
	return m.Path
}

// accountPersona is a persona of the account as a run plays it.
type accountPersona struct {
	spec    *controlplanev1.PersonaSpec
	ref     e2e.PersonaRef
	account trials.AccountRef
}

// accountSet is the personas of the account that the entries of --persona name, read once before the run.
type accountSet struct {
	id     string
	byName map[string]accountPersona
	order  []string
}

func (a *accountSet) get(name string) (accountPersona, bool) {
	if a == nil {
		return accountPersona{}, false
	}
	p, ok := a.byName[name]
	return p, ok
}

// describe says which stored persona each account entry was read as: the account, the persona and its version.
func (a *accountSet) describe(w io.Writer) {
	if a == nil {
		return
	}
	for _, name := range a.order {
		p := a.byName[name]
		_, _ = fmt.Fprintf(w, "persona account:%s: account %s, persona %s, version %d, digest %s\n", name, a.id, p.account.PersonaID, p.account.Version, p.ref.Digest[:12])
	}
}

// lookupAccountPersonas reads the persona of every account:<name> entry of a new run, before the target is contacted and before a job
// is written. It returns nil when no entry names one, and always when the run is a resume: a job holds the snapshot, and the account
// is not asked. A name that is not exactly one persona of the account, or that is not a valid persona, is a usage error.
func lookupAccountPersonas(ctx context.Context, c Config, account string, entries []string) (*accountSet, error) {
	if c.resume {
		return nil, nil
	}
	var names []string
	for _, e := range entries {
		switch {
		case e == "":
			return nil, errors.New("--persona has an empty entry in its list")
		case !isAccountEntry(e):
		case accountName(e) == "":
			return nil, fmt.Errorf("%q needs the name of a persona of the account: account:NAME", e)
		case accountName(e) == e2e.AsWritten:
			return nil, fmt.Errorf("the persona name %q is reserved", e2e.AsWritten)
		default:
			if n := accountName(e); !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	if c.AccountPersonas == nil {
		return nil, errors.New("a persona of an account (account:NAME) is read with the login of robotelos test run; this program has none")
	}
	got, err := c.AccountPersonas(ctx, account, names)
	if err != nil {
		if errors.Is(err, ErrAccountUsage) {
			return nil, err
		}
		return nil, &lookupFailed{err}
	}
	set := &accountSet{id: got.AccountID, byName: map[string]accountPersona{}, order: names}
	for _, name := range names {
		var exact []*controlplanev1.Persona
		for _, p := range got.Matches[name] {
			if p.GetName() == name {
				exact = append(exact, p)
			}
		}
		switch len(exact) {
		case 0:
			return nil, fmt.Errorf("no persona named %q in account %s: the name must match exactly, case included (robotelos persona list shows the names)", name, got.AccountID)
		case 1:
		default:
			var which []string
			for _, p := range exact {
				which = append(which, fmt.Sprintf("%s persona %s", p.GetScope(), p.GetId()))
			}
			return nil, fmt.Errorf("the name %q is ambiguous in account %s: %s; rename one of them", name, got.AccountID, strings.Join(which, " and "))
		}
		p := exact[0]
		spec, err := personas.FromAccount(p)
		if err != nil {
			return nil, fmt.Errorf("persona account:%s: %w", name, err)
		}
		ref, err := e2e.PersonaRefOf(spec)
		if err != nil {
			return nil, err
		}
		snapshot, err := personas.Snapshot(spec)
		if err != nil {
			return nil, err
		}
		set.byName[name] = accountPersona{spec: spec, ref: *ref, account: trials.AccountRef{
			Source: trials.SourceAccount, AccountID: got.AccountID, PersonaID: p.GetId(), Version: p.GetVersion(), Snapshot: snapshot,
		}}
	}
	return set, nil
}

// fromSnapshot is the persona a job recorded from an account, as the run played it. The digest is computed again and must be the one
// the record has (want; empty: the job has none for this spec), so a job file that was edited is refused. The account is not asked.
func fromSnapshot(name string, account trials.AccountRef, want string) (*controlplanev1.PersonaSpec, *e2e.PersonaRef, error) {
	if len(account.Snapshot) == 0 {
		return nil, nil, fmt.Errorf("the job has no snapshot of the persona account:%s", name)
	}
	spec, err := personas.FromSnapshot(account.Snapshot)
	if err != nil {
		return nil, nil, fmt.Errorf("the snapshot of the persona account:%s: %w", name, err)
	}
	ref, err := e2e.PersonaRefOf(spec)
	if err != nil {
		return nil, nil, err
	}
	if want != "" && ref.Digest != want {
		return nil, nil, fmt.Errorf("the snapshot of the persona account:%s does not have the digest the job records: job.json was changed", name)
	}
	return spec, ref, nil
}
