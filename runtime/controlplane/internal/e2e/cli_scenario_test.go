//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/obstest"
	"github.com/robotelos/robotelos/runtime/controlplane/platformtest/stack"
)

// This is the user's journey, driven by the real `robotelos` binary: a real Control API server over a
// real database, two fleets with agents that activate releases into data databases of their own
// (one for dev and stg, one for prod), and the workers that move desired state between them. The
// test does not trust what the CLI prints. After every step it reads the data databases, which is
// where a conversation would find the release it runs.

var (
	cliBuild sync.Once
	cliPath  string
	cliErr   error
)

// buildCLI compiles the robotelos binary once for all tests of the package.
func buildCLI(t *testing.T) string {
	t.Helper()
	cliBuild.Do(func() {
		dir, err := os.MkdirTemp("", "robotelos-cli-")
		if err != nil {
			cliErr = err
			return
		}
		cliPath = filepath.Join(dir, "robotelos"+exeSuffix())
		out, err := exec.Command("go", "build", "-o", cliPath, "github.com/robotelos/robotelos/cmd/robotelos").CombinedOutput()
		if err != nil {
			cliErr = &buildError{err: err, out: string(out)}
		}
	})
	if cliErr != nil {
		t.Fatalf("build the robotelos binary: %v", cliErr)
	}
	return cliPath
}

type buildError struct {
	err error
	out string
}

func (e *buildError) Error() string { return e.err.Error() + "\n" + e.out }

// cli runs the robotelos binary as one user.
type cli struct {
	t      *testing.T
	bin    string
	config string
	api    string
	acct   string
}

// newCLI returns a runner whose contexts are named dev and maint, each with the token of one user.
func newCLI(t *testing.T, api *stack.API, acct, devID, maintID string) *cli {
	t.Helper()
	c := &cli{t: t, bin: buildCLI(t), config: filepath.Join(t.TempDir(), "config"), api: api.Addr, acct: acct}
	for name, id := range map[string]string{"dev": devID, "maint": maintID} {
		out, err := c.exec(id, "context", "set", name, "--api", api.Addr, "--token-env", "ROBOTELOS_E2E_TOKEN", "--use")
		if err != nil {
			t.Fatalf("robotelos context set %s: %v\n%s", name, err, out)
		}
	}
	return c
}

func (c *cli) exec(userID string, args ...string) (string, error) {
	cmd := exec.CommandContext(context.Background(), c.bin, args...)
	cmd.Env = append(os.Environ(), "ROBOTELOS_CONFIG="+c.config, "ROBOTELOS_E2E_TOKEN="+stack.Token(userID), "HOME="+filepath.Dir(c.config))
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.String(), err
}

// run executes `robotelos --context CTX ARGS... --account ACCT` and fails the test on an error.
func (c *cli) run(user, line string) string {
	c.t.Helper()
	out, err := c.try(user, line)
	if err != nil {
		c.t.Fatalf("robotelos %s: %v\n%s", line, err, out)
	}
	return out
}

func (c *cli) try(user, line string) (string, error) {
	c.t.Helper()
	ids := map[string]string{}
	_ = ids
	out, err := c.exec(c.userID(user), append([]string{"--context", user}, append(strings.Fields(line), "--account", c.acct)...)...)
	c.t.Logf("$ robotelos %s\n%s", line, strings.TrimRight(out, "\n"))
	return out, err
}

var userIDs sync.Map

func (c *cli) userID(name string) string {
	v, ok := userIDs.Load(c.config + name)
	if !ok {
		c.t.Fatalf("unknown user %q", name)
	}
	return v.(string)
}

func (c *cli) register(name, id string) { userIDs.Store(c.config+name, id) }

func (c *cli) fails(user, line, want string) {
	c.t.Helper()
	out, err := c.try(user, line)
	if err == nil || !strings.Contains(out, want) {
		c.t.Fatalf("robotelos %s: err = %v, output %q; want a failure containing %q", line, err, out, want)
	}
}

// field returns the text after "name: " on its line.
func field(out, name string) string {
	for _, line := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), name+": "); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func versionsIn(table, env string) string {
	for _, line := range strings.Split(table, "\n") {
		if f := strings.Fields(line); len(f) >= 3 && f[0] == env {
			return f[2]
		}
	}
	return "-"
}

func TestTheCommandLineTakesAnAgentFromDraftToProductionAndTheDataPlanesFollow(t *testing.T) {
	s := stack.New(t)
	api := s.ServeAPI(t, "")
	tn := s.NewTenant()
	nonprod := newDataSite(t, s, "nonprod", tn.Account) // serves dev and stg
	prod := newDataSite(t, s, "prod", tn.Account)       // serves prod
	acct := tn.Account.ID

	c := newCLI(t, api, acct, tn.Developer.UserID, tn.Maintainer.UserID)
	c.register("dev", tn.Developer.UserID)
	c.register("maint", tn.Maintainer.UserID)
	converge := func() { t.Helper(); converge(t, s, nonprod.site, prod.site) }

	write := func(name, body string) string {
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, []byte("apiVersion: robotelos.io/v1\n"+body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	agentFile := func(name, extra string) string {
		return write(name+".yaml", "kind: Agent\nmetadata:\n  name: "+name+"\nspec:\n  model: "+tn.Deps.ModelVersionID+"\n  prompt: "+tn.Deps.PromptVersionID+"\n"+extra)
	}
	versionFile := func(name string) string {
		return write(name+"-version.yaml", "kind: AgentRelease\nmetadata:\n  agent: "+name+"\n")
	}
	rolloutFile := func(name, env string, version int) string {
		return write(name+"-"+env+".yaml", "kind: AgentRollout\nmetadata:\n  agent: "+name+"\n  environment: "+env+"\nspec:\n  version: "+strconv.Itoa(version)+"\n")
	}
	evalFile := func(name, env string, version int) string {
		return write(name+"-eval-"+env+".yaml", "kind: Evaluation\nspec:\n  agent: "+name+"\n  version: "+strconv.Itoa(version)+"\n  environment: "+env+"\n  name: regression\n  passed: true\n")
	}
	agentID := func(name string) string { return strings.Fields(c.run("dev", "get agent "+name))[0] }
	digest := func(name string, version int) string {
		return field(c.run("dev", "get release "+name+"/"+strconv.Itoa(version)), "digest")
	}
	// served is what the data plane of an environment would load for an agent: the digest its
	// pointer names, or "" when it has no pointer.
	served := func(name, env string) string {
		site := nonprod
		if env == "prod" {
			site = prod
		}
		d, _, _, state, ok := site.active(acct, agentID(name), env)
		if !ok || state != "ACTIVE" {
			return ""
		}
		return d
	}
	// ship takes a published version through dev and stg and records that it passed in stg.
	ship := func(name string, version int) {
		c.run("dev", "apply -f "+rolloutFile(name, "dev", version))
		converge()
		c.run("dev", "apply -f "+rolloutFile(name, "stg", version))
		converge()
		c.run("dev", "apply -f "+evalFile(name, "stg", version))
	}

	// A maintainer turns staging on.
	c.run("maint", "apply -f "+write("stg.yaml", "kind: Environment\nmetadata:\n  name: stg\nspec:\n  enabled: true\n"))

	// 1. A new agent is a draft. Nothing is in any data database, and nothing can be rolled out.
	c.run("dev", "apply -f "+agentFile("support", ""))
	converge()
	if n := nonprod.count(t, "compiled_releases") + prod.count(t, "compiled_releases"); n != 0 {
		t.Fatalf("%d releases in the data databases for a draft", n)
	}
	c.fails("dev", "apply -f "+rolloutFile("support", "dev", 1), "NotFound")

	// 2. Publishing makes version 1; it still runs nowhere.
	c.run("dev", "apply -f "+versionFile("support"))
	converge()
	v1 := digest("support", 1)
	if served("support", "dev") != "" || served("support", "stg") != "" || served("support", "prod") != "" {
		t.Fatal("a published version runs somewhere before it was rolled out")
	}

	// 3. Rollouts to dev and stg reach the nonprod data database, and only it.
	c.run("dev", "apply -f "+rolloutFile("support", "dev", 1))
	converge()
	if got := served("support", "dev"); got != v1 {
		t.Fatalf("dev serves %q, want %q", got, v1)
	}
	if out := c.run("dev", "get rollout support/dev"); field(out, "phase") != "Ready (observed generation 1)" {
		t.Fatalf("once the fleet has applied it, dev should be Ready at generation 1:\n%s", out)
	}
	c.run("dev", "apply -f "+rolloutFile("support", "stg", 1))
	converge()
	if got := served("support", "stg"); got != v1 {
		t.Fatalf("stg serves %q, want %q", got, v1)
	}
	if prod.count(t, "compiled_releases") != 0 {
		t.Fatal("production's data database received a release before production was asked for")
	}
	c.run("dev", "apply -f "+evalFile("support", "stg", 1))

	// 4. Production waits for approval and stays empty; approving fills it with the same digest.
	out := c.run("dev", "apply -f "+rolloutFile("support", "prod", 1))
	promotion := strings.Fields(strings.SplitN(out, "promotion/", 2)[1])[0]
	converge()
	if served("support", "prod") != "" || prod.count(t, "compiled_releases") != 0 {
		t.Fatal("production's data database changed before the promotion was approved")
	}
	c.fails("dev", "approve promotion "+promotion, "PermissionDenied")
	c.run("maint", "approve promotion "+promotion+" --comment ok")
	converge()
	if got := served("support", "prod"); got != v1 {
		t.Fatalf("prod serves %q after approval, want %q", got, v1)
	}
	if out := c.run("dev", "get rollout support/prod"); !strings.HasPrefix(field(out, "phase"), "Ready") {
		t.Fatalf("production should be Ready after the fleet applied it:\n%s", out)
	}

	// 5. A rejected promotion never reaches production's data database.
	c.run("dev", "apply -f "+agentFile("faq", ""))
	c.run("dev", "apply -f "+versionFile("faq"))
	ship("faq", 1)
	out = c.run("dev", "apply -f "+rolloutFile("faq", "prod", 1))
	rejected := strings.Fields(strings.SplitN(out, "promotion/", 2)[1])[0]
	c.run("maint", "reject promotion "+rejected+" --comment not-yet")
	converge()
	if served("faq", "prod") != "" {
		t.Fatal("a rejected promotion reached production")
	}
	if _, _, _, _, ok := prod.active(acct, agentID("faq"), "prod"); ok {
		t.Fatal("production has a pointer for a rejected agent")
	}
	if served("faq", "dev") == "" || served("faq", "stg") == "" {
		t.Fatal("the rejected agent should still run in dev and stg")
	}
	c.fails("dev", "get rollout faq/prod", "NotFound")

	// 6. An update makes version 2. Different versions run in different environments, in the data planes.
	c.run("dev", "apply -f "+agentFile("support", "  temperature: 0.2\n"))
	converge()
	if served("support", "dev") != v1 {
		t.Fatal("an unpublished change reached dev")
	}
	c.run("dev", "apply -f "+versionFile("support"))
	v2 := digest("support", 2)
	if v2 == v1 {
		t.Fatal("version 2 has the digest of version 1")
	}
	c.run("dev", "apply -f "+rolloutFile("support", "dev", 2))
	converge()
	if served("support", "dev") != v2 || served("support", "stg") != v1 || served("support", "prod") != v1 {
		t.Fatalf("want dev v2, stg v1, prod v1; got dev=%s stg=%s prod=%s", served("support", "dev"), served("support", "stg"), served("support", "prod"))
	}
	table := c.run("dev", "get rollouts support")
	if versionsIn(table, "dev") != "2" || versionsIn(table, "stg") != "1" || versionsIn(table, "prod") != "1" {
		t.Fatalf("the CLI disagrees with the data planes:\n%s", table)
	}

	// 7. Version 2 follows the path; production stays on 1 until approval.
	c.run("dev", "apply -f "+rolloutFile("support", "stg", 2))
	converge()
	c.run("dev", "apply -f "+evalFile("support", "stg", 2))
	out = c.run("dev", "apply -f "+rolloutFile("support", "prod", 2))
	second := strings.Fields(strings.SplitN(out, "promotion/", 2)[1])[0]
	converge()
	if served("support", "prod") != v1 {
		t.Fatal("production changed before the second promotion was approved")
	}
	c.run("maint", "approve promotion "+second)
	converge()
	if served("support", "dev") != v2 || served("support", "stg") != v2 || served("support", "prod") != v2 {
		t.Fatalf("want v2 everywhere; got dev=%s stg=%s prod=%s", served("support", "dev"), served("support", "stg"), served("support", "prod"))
	}
	if n := prod.count(t, "compiled_releases"); n != 2 {
		t.Fatalf("production's data database holds %d releases of the agents it serves, want 2 (versions 1 and 2 of support)", n)
	}

	// 8. Going back is applying the earlier version, and the data plane follows.
	c.run("dev", "apply -f "+rolloutFile("support", "dev", 1))
	converge()
	if served("support", "dev") != v1 || served("support", "prod") != v2 {
		t.Fatalf("want dev v1 and prod v2; got dev=%s prod=%s", served("support", "dev"), served("support", "prod"))
	}
}

// The same user, on the unhappy paths: a fleet that is away, an agent that restarts, a change made on
// stale information, stopping an environment, and asking again after a rejection. Each check is made
// where it matters, in the data database.
func TestTheCommandLineOnTheUnhappyPathsKeepsTheDataPlanesHonest(t *testing.T) {
	s := stack.New(t)
	api := s.ServeAPI(t, "")
	tn := s.NewTenant()
	nonprod := newDataSite(t, s, "nonprod", tn.Account)
	prod := newDataSite(t, s, "prod", tn.Account)
	acct := tn.Account.ID
	c := newCLI(t, api, acct, tn.Developer.UserID, tn.Maintainer.UserID)
	c.register("dev", tn.Developer.UserID)
	c.register("maint", tn.Maintainer.UserID)
	converge := func(sites ...*site) { t.Helper(); converge(t, s, sites...) }
	both := func() { t.Helper(); converge(nonprod.site, prod.site) }
	write := func(name, body string) string {
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, []byte("apiVersion: robotelos.io/v1\n"+body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	rollout := func(env, extraMeta, spec string) string {
		return write("r-"+env+".yaml", "kind: AgentRollout\nmetadata:\n  agent: support\n  environment: "+env+"\n"+extraMeta+"spec:\n"+spec)
	}
	one := "  version: 1\n"
	c.run("dev", "apply -f "+write("a.yaml", "kind: Agent\nmetadata:\n  name: support\nspec:\n  model: "+tn.Deps.ModelVersionID+"\n  prompt: "+tn.Deps.PromptVersionID+"\n"))
	c.run("dev", "apply -f "+write("v.yaml", "kind: AgentRelease\nmetadata:\n  agent: support\n"))
	agent := strings.Fields(c.run("dev", "get agent support"))[0]
	phase := func(env string) string { return field(c.run("dev", "get rollout support/"+env), "phase") }

	// A fleet that is away: the control plane records the change and says it is not applied.
	c.run("dev", "apply -f "+rollout("dev", "", one))
	converge(prod.site) // only the production fleet is running
	if _, _, _, _, ok := nonprod.active(acct, agent, "dev"); ok {
		t.Fatal("a fleet that was not running activated a release")
	}
	if p := phase("dev"); strings.HasPrefix(p, "Ready") || strings.HasPrefix(p, "Applied") {
		t.Fatalf("with the fleet away the rollout says %q", p)
	}
	both()
	if p := phase("dev"); !strings.HasPrefix(p, "Ready") {
		t.Fatalf("after the fleet came back the rollout says %q, want Ready", p)
	}

	// The pointer's generation is the rollout's generation.
	_, _, gen, _ := nonprod.pointer(t, acct, agent, "dev")
	if got := field(c.run("dev", "get rollout support/dev"), "generation"); got != strconv.FormatInt(gen, 10) {
		t.Fatalf("the CLI says generation %s, the data plane holds %d", got, gen)
	}

	// An agent that restarts with a cold cache converges to the same state and writes nothing twice.
	releases := nonprod.count(t, "compiled_releases")
	cache, err := fleet.NewFileCache(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writer, err := releasestore.NewWriter(nonprod.data.Writer)
	if err != nil {
		t.Fatal(err)
	}
	opts := fast()
	opts.Marks = writer // the Writer stores revisions, so the agent reads its marks
	if nonprod.agent, err = fleet.New(nonprod.link, writer, nonprod.infra, cache, opts); err != nil {
		t.Fatal(err)
	}
	both()
	if nonprod.count(t, "compiled_releases") != releases {
		t.Fatal("a restarted agent wrote a release again")
	}
	if _, _, again, _ := nonprod.pointer(t, acct, agent, "dev"); again != gen {
		t.Fatalf("a restart moved the pointer from generation %d to %d", gen, again)
	}

	// A change made on stale information is refused and changes nothing.
	c.fails("dev", "apply -f "+rollout("dev", "  generation: 99\n", "  version: 1\n"), "Aborted")
	if _, _, again, _ := nonprod.pointer(t, acct, agent, "dev"); again != gen {
		t.Fatal("a refused change moved the pointer")
	}

	// Stopping an environment: only a maintainer may, and the data plane stops serving it.
	c.fails("dev", "apply -f "+rollout("dev", "", one+"  revoked: true\n"), "PermissionDenied")
	c.fails("dev", "revoke rollout support/dev", "PermissionDenied")
	c.run("maint", "apply -f "+rollout("dev", "", one+"  revoked: true\n"))
	both()
	if _, _, _, state, ok := nonprod.active(acct, agent, "dev"); !ok || state == "ACTIVE" {
		t.Fatalf("after stopping dev its pointer is ok=%v state=%q, want a pointer that is not ACTIVE", ok, state)
	}
	if out := c.run("dev", "get rollout support/dev"); field(out, "state") != "REVOKED" {
		t.Fatalf("the CLI should show REVOKED:\n%s", out)
	}
	// It can serve again, as a new generation, and the pointer moves forward.
	c.run("dev", "apply -f "+rollout("dev", "", one))
	both()
	if _, _, after, state := nonprod.pointer(t, acct, agent, "dev"); state != "ACTIVE" || after <= gen {
		t.Fatalf("serving again: state %q generation %d, want ACTIVE and more than %d", state, after, gen)
	}

	// After a rejection the same request can be made again and approved.
	c.run("maint", "apply -f "+write("stg.yaml", "kind: Environment\nmetadata:\n  name: stg\nspec:\n  enabled: true\n"))
	c.run("dev", "apply -f "+rollout("stg", "", one))
	both()
	c.run("dev", "apply -f "+write("e.yaml", "kind: Evaluation\nspec:\n  agent: support\n  version: 1\n  environment: stg\n  name: regression\n  passed: true\n"))
	first := strings.Fields(strings.SplitN(c.run("dev", "apply -f "+rollout("prod", "", one)), "promotion/", 2)[1])[0]
	c.run("maint", "reject promotion "+first)
	both()
	if _, _, _, _, ok := prod.active(acct, agent, "prod"); ok {
		t.Fatal("a rejected promotion reached production")
	}
	again := strings.Fields(strings.SplitN(c.run("dev", "apply -f "+rollout("prod", "", one)), "promotion/", 2)[1])[0]
	if again == first {
		t.Fatal("the same promotion came back after a rejection")
	}
	c.fails("maint", "approve promotion "+first, "FailedPrecondition") // a decided promotion cannot be decided again
	c.run("maint", "approve promotion "+again)
	both()
	if _, _, _, state := prod.pointer(t, acct, agent, "prod"); state != "ACTIVE" {
		t.Fatalf("production state %q after the second approval", state)
	}

	// Production can be stopped by a maintainer, and the data plane follows.
	c.run("maint", "apply -f "+rollout("prod", "", one+"  revoked: true\n"))
	both()
	if _, _, _, state, _ := prod.active(acct, agent, "prod"); state == "ACTIVE" {
		t.Fatal("production still serves after it was stopped")
	}
}

// Two accounts share the same fleets and data databases. Each has an agent with the same name; the
// data plane keeps them apart, and neither user can reach, name or approve anything of the other.
func TestTwoAccountsOnSharedFleetsStayApartThroughTheCommandLine(t *testing.T) {
	s := stack.New(t)
	api := s.ServeAPI(t, "")
	a, b := s.NewTenant(), s.NewTenant()
	nonprod := newDataSite(t, s, "nonprod", a.Account, b.Account)
	prod := newDataSite(t, s, "prod", a.Account, b.Account)
	ca := newCLI(t, api, a.Account.ID, a.Developer.UserID, a.Maintainer.UserID)
	ca.register("dev", a.Developer.UserID)
	ca.register("maint", a.Maintainer.UserID)
	cb := newCLI(t, api, b.Account.ID, b.Developer.UserID, b.Maintainer.UserID)
	cb.register("dev", b.Developer.UserID)
	cb.register("maint", b.Maintainer.UserID)

	setup := func(c *cli, tn stack.Tenant) (agentID, digest string) {
		write := func(name, body string) string {
			p := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(p, []byte("apiVersion: robotelos.io/v1\n"+body), 0o600); err != nil {
				t.Fatal(err)
			}
			return p
		}
		c.run("dev", "apply -f "+write("a.yaml", "kind: Agent\nmetadata:\n  name: support\nspec:\n  model: "+tn.Deps.ModelVersionID+"\n  prompt: "+tn.Deps.PromptVersionID+"\n"))
		c.run("dev", "apply -f "+write("v.yaml", "kind: AgentRelease\nmetadata:\n  agent: support\n"))
		c.run("dev", "apply -f "+write("r.yaml", "kind: AgentRollout\nmetadata:\n  agent: support\n  environment: dev\nspec:\n  version: 1\n"))
		converge(t, s, nonprod.site, prod.site)
		return strings.Fields(c.run("dev", "get agent support"))[0], field(c.run("dev", "get release support/1"), "digest")
	}
	idA, digestA := setup(ca, a)
	idB, digestB := setup(cb, b)
	if idA == idB || digestA == digestB {
		t.Fatalf("two accounts' agents share an id or a digest: %s %s", idA, idB)
	}

	// The shared data database holds one pointer per account, each with its own release.
	dA, _, _, _ := nonprod.pointer(t, a.Account.ID, idA, "dev")
	dB, _, _, _ := nonprod.pointer(t, b.Account.ID, idB, "dev")
	if dA != digestA || dB != digestB {
		t.Fatalf("the data plane mixed the accounts up: %s %s", dA, dB)
	}
	if _, _, _, _, ok := nonprod.active(b.Account.ID, idA, "dev"); ok {
		t.Fatal("account B has a pointer for account A's agent")
	}
	if n := nonprod.count(t, "serving_releases"); n != 2 {
		t.Fatalf("%d pointers, want 2", n)
	}

	// B's user cannot read A's agent by id, name A's account, or touch A's promotions.
	cb.fails("dev", "get release "+idA+"/1", "NotFound")
	cb.fails("dev", "get rollout "+idA+"/dev", "NotFound")
	out, err := cb.exec(b.Developer.UserID, "--context", "dev", "get", "agents", "--account", a.Account.ID)
	if err == nil || !strings.Contains(out, "PermissionDenied") {
		t.Fatalf("listing another account's agents = %v %q, want PermissionDenied", err, out)
	}
	bFile := filepath.Join(t.TempDir(), "x.yaml")
	if err := os.WriteFile(bFile, []byte("apiVersion: robotelos.io/v1\nkind: AgentRollout\nmetadata:\n  agent: "+idA+"\n  environment: dev\nspec:\n  version: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cb.fails("dev", "apply -f "+bFile, "NotFound") // B's account, A's agent id

	// A's pending promotion cannot be seen or decided from B.
	stgOn := filepath.Join(t.TempDir(), "stg.yaml")
	if err := os.WriteFile(stgOn, []byte("apiVersion: robotelos.io/v1\nkind: Environment\nmetadata:\n  name: stg\nspec:\n  enabled: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ca.run("maint", "apply -f "+stgOn)
	rolloutA := func(env string) string {
		p := filepath.Join(t.TempDir(), env+".yaml")
		if err := os.WriteFile(p, []byte("apiVersion: robotelos.io/v1\nkind: AgentRollout\nmetadata:\n  agent: support\n  environment: "+env+"\nspec:\n  version: 1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	ca.run("dev", "apply -f "+rolloutA("stg"))
	converge(t, s, nonprod.site, prod.site)
	evalA := filepath.Join(t.TempDir(), "e.yaml")
	if err := os.WriteFile(evalA, []byte("apiVersion: robotelos.io/v1\nkind: Evaluation\nspec:\n  agent: support\n  version: 1\n  environment: stg\n  name: r\n  passed: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ca.run("dev", "apply -f "+evalA)
	pending := strings.Fields(strings.SplitN(ca.run("dev", "apply -f "+rolloutA("prod")), "promotion/", 2)[1])[0]
	cb.fails("maint", "approve promotion "+pending, "NotFound")
	cb.fails("dev", "get promotion "+pending, "NotFound")
	ca.run("maint", "approve promotion "+pending)
	converge(t, s, nonprod.site, prod.site)
	if _, _, _, _, ok := prod.active(a.Account.ID, idA, "prod"); !ok {
		t.Fatal("A's approved promotion did not reach production")
	}
	if _, _, _, _, ok := prod.active(b.Account.ID, idB, "prod"); ok {
		t.Fatal("B has a production pointer it never asked for")
	}
}

// A pipeline that already has a trace passes it on in TRACEPARENT; every call the command makes then
// belongs to that trace, so one `robotelos apply` can be followed from the pipeline through the Control
// API to its database work. With an exporter configured the command also reports its own span.
func TestTheCommandLineContinuesTheTraceOfItsEnvironmentAndReportsItsOwnSpan(t *testing.T) {
	rec := obstest.Install(t) // the server side of this test process records what it receives
	s := stack.New(t)
	api := s.ServeAPI(t, "")
	tn := s.NewTenant()
	c := newCLI(t, api, tn.Account.ID, tn.Developer.UserID, tn.Maintainer.UserID)
	const traceID, parentID = "4bf92f3577b34da6a3ce929d0e0e4736", "00f067aa0ba902b7"

	cmd := exec.CommandContext(context.Background(), c.bin, "--context", "dev", "get", "agents", "--account", tn.Account.ID)
	cmd.Env = append(os.Environ(), "ROBOTELOS_CONFIG="+c.config, "ROBOTELOS_E2E_TOKEN="+stack.Token(tn.Developer.UserID), "HOME="+filepath.Dir(c.config),
		"TRACEPARENT=00-"+traceID+"-"+parentID+"-01", "OTEL_TRACES_EXPORTER=console", "OTEL_METRICS_EXPORTER=none", "OTEL_LOGS_EXPORTER=none")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("robotelos get agents: %v\n%s", err, out.String())
	}

	var server bool
	for _, sp := range rec.Spans() {
		if sp.SpanKind == trace.SpanKindServer && sp.SpanContext.TraceID().String() == traceID {
			server = true
		}
	}
	if !server {
		t.Fatalf("the Control API saw no call in trace %s: the command did not propagate TRACEPARENT; spans: %d", traceID, len(rec.Spans()))
	}
	// The command's own span is exported, in the same trace, under the parent the pipeline gave.
	if !strings.Contains(out.String(), `"Name":"robotelos get"`) || !strings.Contains(out.String(), traceID) || !strings.Contains(out.String(), parentID) {
		t.Fatalf("the command did not report its own span under the pipeline's trace:\n%s", out.String())
	}
}

// A draft is tested on dev as a preview, and the tested bytes are what ships: nothing of the preview
// reaches staging or production, and the published version that follows serves the identical release.
func TestADraftIsTestedOnDevAsAPreviewAndTheSameReleaseIsPublishedAndPromoted(t *testing.T) {
	s := stack.New(t)
	api := s.ServeAPI(t, "")
	tn := s.NewTenant()
	nonprod := newDataSite(t, s, "nonprod", tn.Account)
	prod := newDataSite(t, s, "prod", tn.Account)
	acct := tn.Account.ID
	c := newCLI(t, api, acct, tn.Developer.UserID, tn.Maintainer.UserID)
	c.register("dev", tn.Developer.UserID)
	c.register("maint", tn.Maintainer.UserID)
	write := func(name, body string) string {
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, []byte("apiVersion: robotelos.io/v1\n"+body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	version := func(preview bool) string {
		spec := ""
		if preview {
			spec = "spec:\n  preview: true\n"
		}
		return write("v.yaml", "kind: AgentRelease\nmetadata:\n  agent: support\n"+spec)
	}
	rollout := func(env string, v int) string {
		return write(env+".yaml", "kind: AgentRollout\nmetadata:\n  agent: support\n  environment: "+env+"\nspec:\n  version: "+strconv.Itoa(v)+"\n")
	}
	converge := func() { t.Helper(); converge(t, s, nonprod.site, prod.site) }

	c.run("maint", "apply -f "+write("stg.yaml", "kind: Environment\nmetadata:\n  name: stg\nspec:\n  enabled: true\n"))
	c.run("dev", "apply -f "+write("a.yaml", "kind: Agent\nmetadata:\n  name: support\nspec:\n  model: "+tn.Deps.ModelVersionID+"\n  prompt: "+tn.Deps.PromptVersionID+"\n"))
	agent := strings.Fields(c.run("dev", "get agent support"))[0]

	// Test the draft: a preview, in dev. The nonprod data plane serves it; nothing else does.
	c.run("dev", "apply -f "+version(true))
	c.run("dev", "apply -f "+rollout("dev", 1))
	converge()
	tested, _, _, state, ok := nonprod.active(acct, agent, "dev")
	if !ok || state != "ACTIVE" || tested == "" {
		t.Fatalf("dev does not serve the preview: ok=%v state=%q", ok, state)
	}
	c.fails("dev", "apply -f "+rollout("stg", 1), "preview")
	c.fails("dev", "apply -f "+rollout("prod", 1), "preview")
	converge()
	if _, _, _, _, ok := nonprod.active(acct, agent, "stg"); ok {
		t.Fatal("staging serves a preview")
	}
	if prod.count(t, "compiled_releases") != 0 {
		t.Fatal("production's data database received a preview")
	}

	// Happy with it: publish. The draft did not change, so the release is the very bytes that were tested.
	c.run("dev", "apply -f "+version(false))
	published := field(c.run("dev", "get release support/2"), "digest")
	if published != tested {
		t.Fatalf("the published digest %s differs from the tested preview's %s", published, tested)
	}
	// The preview is not the evidence: version 2 has to run in dev and be evaluated on its own.
	c.run("dev", "apply -f "+rollout("dev", 2))
	c.run("dev", "apply -f "+rollout("stg", 2))
	converge()
	c.run("dev", "apply -f "+write("e.yaml", "kind: Evaluation\nspec:\n  agent: support\n  version: 2\n  environment: stg\n  name: regression\n  passed: true\n"))
	out := c.run("dev", "apply -f "+rollout("prod", 2))
	c.run("maint", "approve promotion "+strings.Fields(strings.SplitN(out, "promotion/", 2)[1])[0])
	converge()
	got, _, _, state, ok := prod.active(acct, agent, "prod")
	if !ok || state != "ACTIVE" || got != tested {
		t.Fatalf("production serves %q (ok=%v, %s), want the tested release %q", got, ok, state, tested)
	}
}

// exeSuffix is what a built command needs to be started by name: Windows runs only files with an
// executable extension.
func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}
