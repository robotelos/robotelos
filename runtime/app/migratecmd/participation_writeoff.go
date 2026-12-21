// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
)

const (
	stuckParticipationsUsage = "usage: robotelos-migrate stuck-participations [--limit N]"
	writeOffUsage            = "usage: robotelos-migrate write-off-participation --account A --call C --generation G --activation ID --operator NAME --reason TEXT [--yes]"

	operatorURLVariable = "ROBOTELOS_PARTICIPATION_OPERATOR_DATABASE_URL"
	defaultStuckLimit   = 100
	// mostStuckListed is below the limit of the store by one: the command asks for one more, to say that there are more.
	mostStuckListed = participationstore.MostStuck - 1
	// operatorTimeout bounds one command. A write-off is a few statements; the limits of the store are far below it.
	operatorTimeout = 30 * time.Second

	sqlstateUndefinedTable  = "42P01"
	sqlstateUndefinedObject = "42704"
)

const stuckParticipationsLong = `List the assistants in phone calls that nobody could prove gone: the activations in the state closing, the one that
has been closing for longest first. A sweep tries to take each of them out again and again,
once a process runs the sweep; none does yet. Use this command to find what write-off-participation is for. An assistant
that is leaving a call right now is listed too, for some seconds. CLOSING FOR counts from the moment the activation began
to close, on the clock of the database, not from the request for the assistant. An activation that began to close before
the database kept that moment counts from its request: too long, never too short.

The command shows what the database says, on the clock of the database. A process that holds the call (its lease runs) is
marked held: it MAY go on trying to take the assistant out until the call ends.

Use the database of the participation controllers (the data database of a Helm install). The output names the server and the
database. The command only reads. Neither the URL nor its password is ever printed.

Environment:
  ` + operatorURLVariable + `
                             PostgreSQL connection string of an operator login (read from the environment only); there is
                             no fallback to ROBOTELOS_DATABASE_URL`

const writeOffLong = `Write one activation off: the assistant of a phone call cannot be proved gone, and it never will be. Use it when the
media server is gone for good (destroyed or never coming back), not when it is only down: a down server can come back and
answer, and the sweep can then remove the assistant and prove it, once a process runs the sweep; none does yet.

What it does: it records your name, the reason and your database login, and sets the state of the activation from closing
to written_off. It writes nothing else, and only a closing activation whose settle time has passed. Without --yes it only
shows the activation and what would happen, and says whether --yes would be refused (exit status 1 then).

What it does not do:
  - There is no undo. Nothing leaves the state written_off.
  - The call stays blocked for a new assistant. Nobody has proved that the old one is gone.
  - If the media server comes back, the search for leftovers removes the assistant once a process runs that search; no
    process runs it yet.
  - A process that holds the call (its lease runs) MAY go on trying to take the assistant out until the call ends. The
    command says so when it sees such a lease.

Repeat it as often as you like: a repeat shows the first record and changes nothing. If the result is unknown (the
connection was lost at the commit), run the same command again.

The name you type is a claim; the database login is the proof. Make one login per person, in the group of the operators:
  robotelos-migrate roles --role jane_op=robotelos_participation_operator
Do not put phone numbers or customer data into the reason: it is kept as it is, and the records of the operators can be read
by every operator.

Use the database of the participation controllers. The output names the server and the database. Neither the URL nor its
password is ever printed.

Environment:
  ` + operatorURLVariable + `
                             PostgreSQL connection string of your operator login (read from the environment only); there is
                             no fallback to ROBOTELOS_DATABASE_URL`

// writeOffRequest is what the person typed.
type writeOffRequest struct {
	key                       participationstore.Key
	activation, operator, why string
	confirmed                 bool
}

// operatorSession is an operator on a database, with the names that its output uses.
type operatorSession struct {
	op     *participationstore.Operator
	where  string
	closer func()
}

func runStuckParticipations(ctx context.Context, env Env, limit int) error {
	if limit < 1 || limit > mostStuckListed {
		return clikit.Usagef("--limit is 1 to %d", mostStuckListed)
	}
	at, err := operatorDatabase(env)
	if err != nil {
		return err
	}
	return redact(at.url, listStuck(ctx, env, at, limit))
}

func listStuck(ctx context.Context, env Env, at operatorAddress, limit int) error {
	ctx, cancel := context.WithTimeout(ctx, operatorTimeout)
	defer cancel()
	s, err := openOperator(ctx, at)
	if err != nil {
		return err
	}
	defer s.closer()
	entries, err := s.op.Stuck(ctx, limit+1)
	if err != nil {
		return s.explain(err)
	}
	return printStuck(env.Stdout, s.where, entries, limit)
}

func printStuck(w io.Writer, where string, entries []participationstore.Entry, limit int) error {
	if len(entries) == 0 {
		_, err := fmt.Fprintf(w, "nothing is stuck in %s\n", where)
		return err
	}
	more := len(entries) > limit
	if more {
		entries = entries[:limit]
	}
	held := false
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintf(tw, "stuck activations in %s, as of %s\n", where, entries[0].Now.UTC().Format(time.RFC3339))
	_, _ = fmt.Fprintln(tw, "ACCOUNT\tCALL\tGEN\tACTIVATION\tPROVIDER\tRESOURCE\tOBSERVED\tCHECKS\tCLOSING FOR\tHELD")
	for _, e := range entries {
		held = held || e.Held
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\t%s\t%s\t%d\t%s\t%s\n", safe(e.Key.Account), safe(e.Key.Call), e.Key.Generation,
			safe(e.ActivationID), safe(e.Provider), safe(e.Resource), safe(e.Observed), e.Checks, closingFor(e), yesNo(e.Held))
	}
	if err := tw.Flush(); err != nil {
		return fmt.Errorf("print the list: %w", err)
	}
	if held {
		_, _ = fmt.Fprintln(w, heldText)
	}
	if more {
		_, _ = fmt.Fprintf(w, "there are more stuck activations than the %d shown (the longest closing first); use --limit to see more\n", limit)
	}
	return nil
}

const heldText = "held: a process holds this call and MAY go on trying to take the assistant out until the call ends"

func runWriteOffParticipation(ctx context.Context, env Env, r writeOffRequest) error {
	w := participationstore.WriteOff{Key: r.key, ActivationID: r.activation, Operator: r.operator, Reason: r.why}
	if err := w.Check(); err != nil {
		return clikit.Usage(fmt.Errorf("%w\n%s", err, writeOffUsage))
	}
	at, err := operatorDatabase(env)
	if err != nil {
		return err
	}
	return redact(at.url, writeOff(ctx, env, at, w, r.confirmed))
}

func writeOff(ctx context.Context, env Env, at operatorAddress, w participationstore.WriteOff, confirmed bool) error {
	ctx, cancel := context.WithTimeout(ctx, operatorTimeout)
	defer cancel()
	s, err := openOperator(ctx, at)
	if err != nil {
		return err
	}
	defer s.closer()
	e, err := s.op.Find(ctx, w.Key, w.ActivationID)
	if err != nil {
		return s.explain(err)
	}
	if err := printEntry(env.Stdout, s.where, e); err != nil {
		return err
	}
	if e.Record != nil {
		return printRecord(env.Stdout, *e.Record, "already written off, nothing to do")
	}
	if why := refusal(e); why != "" {
		return fmt.Errorf("this would be refused, %s; nothing was changed", why)
	}
	if !confirmed {
		_, err := fmt.Fprintf(env.Stdout, "would write this activation off as %s, reason %s, and record your database login with it.\n"+
			"There is no undo, and the call stays blocked for a new assistant. The state can change until --yes.\n"+
			"nothing was changed; run it again with --yes\n", safe(w.Operator), safe(w.Reason))
		return err
	}
	rec, err := s.op.WriteOff(ctx, w)
	if err != nil {
		return s.explain(err)
	}
	what := "written off"
	if rec.Already {
		what = "already written off, the first record is shown; this run changed nothing"
	}
	if err := printRecord(env.Stdout, rec, what); err != nil {
		return fmt.Errorf("the activation IS written off; only the output failed: %w", err)
	}
	return nil
}

// refusal says why --yes would be refused on the clock of the database, or returns "".
func refusal(e participationstore.Entry) string {
	switch {
	case e.State != participationstore.StateClosing:
		return fmt.Sprintf("the state is %s, and only a closing activation is written off", safe(e.State))
	case e.SettleAfter.After(e.Now):
		return fmt.Sprintf("a create that began can still arrive until %s on the clock of the database", e.SettleAfter.UTC().Format(time.RFC3339))
	}
	return ""
}

func printEntry(w io.Writer, where string, e participationstore.Entry) error {
	_, err := fmt.Fprintf(w, `activation %s of call %s (generation %d, account %s) in %s, as of %s
  state %s, provider %s, resource %s
  observed %s, operation %s, %d checks
  created %s, changed %s, settle time %s
`, safe(e.ActivationID), safe(e.Key.Call), e.Key.Generation, safe(e.Key.Account), where, e.Now.UTC().Format(time.RFC3339),
		safe(e.State), safe(e.Provider), safe(e.Resource), safe(e.Observed), safe(e.Operation), e.Checks,
		e.Created.UTC().Format(time.RFC3339), e.Changed.UTC().Format(time.RFC3339), settleText(e))
	if err == nil && e.State == participationstore.StateClosing {
		_, err = fmt.Fprintf(w, "  closing since %s (%s)\n", e.Closing.UTC().Format(time.RFC3339), closingFor(e))
	}
	if err == nil && e.Held {
		_, err = fmt.Fprintln(w, "  "+heldText)
	}
	return err
}

func printRecord(w io.Writer, r participationstore.Record, what string) error {
	_, err := fmt.Fprintf(w, "%s: operator %s, reason %s, database login %s, at %s\n",
		what, safe(r.Operator), safe(r.Reason), safe(r.Login), r.At.UTC().Format(time.RFC3339))
	return err
}

func settleText(e participationstore.Entry) string {
	if e.SettleAfter.IsZero() {
		return "none"
	}
	return e.SettleAfter.UTC().Format(time.RFC3339)
}

// closingFor is how long the activation has been closing, on the clock of the database. It does not count from the request: an
// assistant that was active for hours and has just begun to close is new in this list.
func closingFor(e participationstore.Entry) string {
	return e.Now.Sub(e.Closing).Round(time.Second).String()
}

func yesNo(b bool) string {
	if b {
		return "held"
	}
	return "-"
}

// safe quotes a value from the database or from the person. A control character and a character that changes the direction of
// the text are escaped, so that a value cannot fake a line of the output or reorder it.
func safe(s string) string { return strconv.QuoteToGraphic(s) }

// operatorAddress is the database of the operator's login. Only where may be printed: url holds the password.
type operatorAddress struct{ url, where string }

// operatorDatabase reads the address of the operator's login. The variable of the owner is never a fallback: an owner is no operator.
func operatorDatabase(env Env) (operatorAddress, error) {
	url := env.Getenv(operatorURLVariable)
	if url == "" {
		return operatorAddress{}, clikit.Usagef("%s is required", operatorURLVariable)
	}
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return operatorAddress{}, clikit.Usagef("%s is not a valid PostgreSQL connection string", operatorURLVariable)
	}
	for _, other := range cfg.Fallbacks { // the output names the server, so there is one; the same server again is another TLS mode
		if other.Host != cfg.Host || other.Port != cfg.Port {
			return operatorAddress{}, clikit.Usagef("%s names more than one server; name the primary only", operatorURLVariable)
		}
	}
	return operatorAddress{url: url, where: fmt.Sprintf("database %s on server %s:%d", safe(cfg.Database), cfg.Host, cfg.Port)}, nil
}

func openOperator(ctx context.Context, at operatorAddress) (*operatorSession, error) {
	d, err := openDatabase(ctx, at.url)
	if err != nil {
		return nil, fmt.Errorf("this run changed nothing: %w", err)
	}
	op, err := participationstore.NewOperator(d.db)
	if err != nil {
		_ = d.Close()
		return nil, fmt.Errorf("this run changed nothing: %w", err)
	}
	return &operatorSession{op: op, closer: func() { _ = d.Close() }, where: at.where}, nil
}

// explain says what an error of the store means. The phase decides, not the code: only the commit of a write-off leaves the
// outcome open. Everything before it means that this run changed nothing, because no COMMIT was sent. It runs before redact,
// which loses the chain of the error.
func (s *operatorSession) explain(err error) error {
	if pe, ok := errors.AsType[*pgconn.PgError](err); ok && (pe.Code == sqlstateUndefinedTable || pe.Code == sqlstateUndefinedObject) {
		return fmt.Errorf("this is not the database of the participation controllers, or its migrations are missing (%s); this run changed nothing: %w", s.where, err)
	}
	switch {
	case errors.Is(err, participationstore.ErrUnknown):
		return fmt.Errorf("it is unknown whether the activation is written off; run the same command again: it shows the first record, or writes the activation off if that has not happened: %w", err)
	case errors.Is(err, participationstore.ErrNotFound):
		return fmt.Errorf("the activation has ended or does not exist; this run changed nothing: %w", err)
	}
	return fmt.Errorf("this run changed nothing: %w", err)
}

func newWriteOffCommands(env Env) (stuck, writeOff *cobra.Command) {
	stuck = &cobra.Command{
		Use:   "stuck-participations [--limit N]",
		Short: "List the assistants in phone calls that nobody could prove gone",
		Long:  stuckParticipationsLong,
		Args:  noArgs(stuckParticipationsUsage),
	}
	limit := stuck.Flags().Int("limit", defaultStuckLimit, "the most activations to list, 1 to "+strconv.Itoa(mostStuckListed))
	stuck.RunE = failing(env, func(cmd *cobra.Command, _ []string) error {
		return runStuckParticipations(cmd.Context(), env, *limit)
	})

	writeOff = &cobra.Command{
		Use:   "write-off-participation --account A --call C --generation G --activation ID --operator NAME --reason TEXT [--yes]",
		Short: "Write off an assistant that cannot be proved gone, for good",
		Long:  writeOffLong,
		Args:  noArgs(writeOffUsage),
	}
	var r writeOffRequest
	f := writeOff.Flags()
	f.StringVar(&r.key.Account, "account", "", "the account of the call")
	f.StringVar(&r.key.Call, "call", "", "the call")
	f.Int64Var(&r.key.Generation, "generation", 0, "the generation of the call")
	f.StringVar(&r.activation, "activation", "", "the activation to write off")
	f.StringVar(&r.operator, "operator", "", "your name, kept in the record (a claim; the database login is the proof)")
	f.StringVar(&r.why, "reason", "", "why the assistant cannot be proved gone; no phone numbers or customer data")
	f.BoolVar(&r.confirmed, "yes", false, "write the activation off; without it the command only shows what it would do")
	writeOff.RunE = failing(env, func(cmd *cobra.Command, _ []string) error {
		return runWriteOffParticipation(cmd.Context(), env, r)
	})
	return stuck, writeOff
}

func noArgs(usage string) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) != 0 {
			return clikit.Usage(errors.New(usage))
		}
		return nil
	}
}
