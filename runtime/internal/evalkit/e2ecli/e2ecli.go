// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package e2ecli is the logic of the robotelos-e2e command: it drives scenario specs against a
// deployed Robotelos the way a client does and reports what the client saw. A program that offers it
// names itself in Config.
package e2ecli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	neturl "net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/catalog"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/judge"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/reportstore"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/simuser"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

// ExitCodes are the process exit codes a program that offers Run reports.
type ExitCodes struct {
	Pass       int // every spec passed, or no regression against the baseline
	Failed     int // a spec failed, a budget was exceeded or a regression was found
	Usage      int // wrong usage or an error
	Incomplete int // nothing failed, but a run was unrunnable or could not judge a required criterion
	Error      int // nothing failed, but a run could not be made
	Cancelled  int // the context ended the run; negative: not told apart
	Locked     int // another runner holds the job directory (--job-dir)
}

// LegacyCodes are the codes robotelos-e2e has always used: everything that is not a pass is 1, and a
// cancelled run is not told apart.
var LegacyCodes = ExitCodes{Pass: 0, Failed: 1, Usage: 2, Incomplete: 1, Error: 1, Cancelled: -1, Locked: 1}

// TestCodes are the codes of robotelos test run: 0 pass, 1 failed, 2 usage, 3 incomplete, 4 error (also an UNKNOWN trial), 5 cancelled, 6 the job directory is in use by another runner.
// resume and regrade use them too (regrade: 2 also when a trial cannot be graded again). robotelos test diff uses 0, 1 (a regression), 2 (not comparable, or a run is missing) and 4 (an UNKNOWN trial on either side; it wins over 1).
var TestCodes = ExitCodes{Pass: 0, Failed: 1, Usage: 2, Incomplete: 3, Error: 4, Cancelled: 5, Locked: 6}

// Config names the program that runs the suite and says which exit codes it uses.
type Config struct {
	Name  string
	Codes ExitCodes
	// VerifyTarget makes Run ask the target for its environment and effects mode first, and refuse
	// what it must not run against. robotelos-e2e leaves it off and keeps trusting --environment.
	VerifyTarget bool
	// AccountPersonas reads the personas of an account for --persona account:NAME, with the login of the command line (see AccountLister).
	// Nil in a program without a login: it refuses account:NAME.
	AccountPersonas AccountLister

	resume        bool                      // set by Resume: --job-dir continues the job instead of starting one
	jobPromptFile string                    // set by Resume: the prompt file the job names; empty: it has the built-in rules
	jobPersonas   map[string]trials.Persona // set by Resume: the persona files the job names, by spec id
	jobMatrix     []trials.MatrixPersona    // set by Resume: the persona matrix of the job
	// openUserModel is a test seam: it opens the model that plays the users. Nil: the Ollama server of --user-model-url.
	openUserModel func(context.Context, models.Config) (simuser.Model, error)
	// openJudgeModel is a test seam: it opens the judge. Nil: the Ollama server of --judge-model-url.
	openJudgeModel func(context.Context, models.Config) (judge.Model, error)
}

// Run runs the suite for args and returns the exit code. It parses the options as the Cobra command
// does (pflag: --name value or --name=value) and takes no positional argument: the specs are --specs
// or --catalog. -h or --help prints the options to stderr and returns Codes.Usage.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer, c Config) int {
	fs := pflag.NewFlagSet(c.Name, pflag.ContinueOnError)
	fs.SetOutput(stderr)
	execute := configureRun(fs, c, false)
	if err := fs.Parse(args); err != nil {
		// pflag prints the usage for -h itself and nothing for any other error.
		if !errors.Is(err, pflag.ErrHelp) {
			_, _ = fmt.Fprintln(stderr, c.Name+": "+err.Error())
		}
		return c.Codes.Usage
	}
	if rest := fs.Args(); len(rest) > 0 {
		_, _ = fmt.Fprintf(stderr, "%s: unexpected argument %q: give every option as --name value and the specs as --specs or --catalog\n", c.Name, rest[0])
		return c.Codes.Usage
	}
	return execute(ctx, nil, stdout, stderr)
}

// ConfigureRun registers shared run options and returns the scenario runner for parsed flags.
func ConfigureRun(fs *pflag.FlagSet, c Config) Action {
	return configureRun(fs, c, true)
}

// Action executes a scenario command after the CLI parses its options.
type Action func(context.Context, []string, io.Writer, io.Writer) int

// configureRun registers the run options on fs; positional says whether the action takes the specs
// directory as its one argument. A flag counts as given when it was parsed or set (fs.Changed).
func configureRun(fs *pflag.FlagSet, c Config, positional bool) Action {
	given := fs.Changed
	var (
		url           = fs.String("url", "", "address of the target: ws://host/v1/ws, host:port for gRPC, or http://host for SSE or discovery")
		transport     = fs.String("transport", "", "ws, grpc or sse; empty: discover the transports the target offers")
		tokenEnv      = fs.String("token-env", "ROBOTELOS_E2E_TOKEN", "the environment variable that holds the token")
		agent         = fs.String("agent", "", "the agent to talk to")
		specs         = fs.String("specs", "", "a directory of spec files")
		catFile       = fs.String("catalog", "", "the scenario catalog (runtime/internal/evalkit/catalog/testdata/catalog.json): with --tier, it chooses the specs instead of --specs")
		catRoot       = fs.String("catalog-root", "runtime/internal", "the directory the catalog's spec paths are relative to")
		tier          = fs.String("tier", "", "smoke or full: which scenarios of the catalog to run")
		profile       = fs.String("profile", "", "scripted or live: which criteria apply; empty: only those that name no profile")
		env           = fs.String("environment", "local", environmentHelp(c.VerifyTarget))
		k             = fs.Int("k", 1, "runs per spec; 1 is a check, more is an evaluation")
		quiet         = fs.Duration("quiet", 0, "silence of the agent that ends a turn; 0: 4s, or 15s with --profile live")
		parallel      = fs.Int("parallel", 1, "how many runs are under way at once (text channel only); each run is judged by its own conversation")
		out           = fs.String("out", "", "write the report here")
		baseline      = fs.String("baseline", "", "compare with this report and exit 1 on a regression")
		storeDir      = fs.String("store", "", "a directory that keeps every run's report under --suite, the profile and the channel")
		suite         = fs.String("suite", "", "the name the reports of this run are kept under (--store); lower-case letters, digits, dot, dash, underscore")
		latest        = fs.Bool("baseline-latest", false, "compare with the latest report in the store of the same suite, profile and channel (--store)")
		tolFailed     = fs.Int("tol-failed", 0, "allowed extra failing runs")
		tolErrors     = fs.Int("tol-errors", 0, "allowed extra runs that could not be made")
		tolUnrun      = fs.Int("tol-unrunnable", 0, "allowed extra runs in which nothing could be judged")
		tolIncomplete = fs.Int("tol-incomplete", 0, "allowed extra runs in which a required criterion could not be judged")
		tolReply      = fs.Float64("tol-latency-pct", 0, "allowed percent by which the P95 of the time to the first answer may be above the baseline's; 0: not gated")
		tolStage      = fs.Float64("tol-stage-pct", 0, "allowed percent by which the P95 of a stage of the call (recognition, turn wait, agent, first audio, speaking) may be above the baseline's; 0: not gated")
		budgetsFile   = fs.String("budgets", "", "a file of quality thresholds per environment (local, dev, stg, prod): the run fails when it is over a ceiling of its environment, and the tolerances of the file stand in for the flags that were not given")
		inspect       = fs.String("inspect-url", "", "the HTTP address of the target's inspection, such as https://staging.example.com: criteria about the state of the system are judged from it, with the token of the run")
		effects       = fs.String("effects-url", "", "the HTTP address of the provider's own record of what it did (GET /v1/effects), such as the sandbox of robotelos dev up: a spec that says what must have been booked is judged on it")
		channel       = fs.String("channel", "text", "text: the user types; voice: the user speaks into a call through the voice caller (--caller-url)")
		callerURL     = fs.String("caller-url", "", "the voice caller service, such as http://127.0.0.1:8091 (--channel voice)")
		callerEnv     = fs.String("caller-token-env", "ROBOTELOS_E2E_CALLER_TOKEN", "the environment variable that holds the voice caller's token")
		voiceURL      = fs.String("voice-robotelos-url", "", "the address of the target as the voice gateway reaches it (a container cannot use 127.0.0.1); empty: --url")
		language      = fs.String("language", "", "the language of the user's speech, such as de or en; empty: the voice services' default")
		listen        = fs.Duration("listen", 0, "how long the speaking user listens for the agent's spoken answer after each utterance, to measure its latency (--channel voice); 0: not at all")
		firstWait     = fs.Duration("first-wait", 0, "how long to wait for the agent's first answer to a message; 0: the spec's own limit")
		evidence      = fs.String("evidence", "", "L0 to L4: how strong the proof of this run is; empty: from the profile (live L3, scripted L2)")
		sweep         = fs.Bool("sweep", false, "run the specs as they are and again with each perturbation (typos, dropped words, no punctuation, ...) and report the fall in the pass rate of each")
		jobDir        = fs.String("job-dir", "", "store every trial in this directory, so that an interrupted job can be continued from it (text channel; only a program that verifies its target offers it)")
		sweepOut      = fs.String("sweep-out", "", "write the sweep report here (--sweep)")
		userName      = fs.String(flagUserModel, "", "the model that plays the user of the specs with a user block of mode model, such as qwen3:8b (Ollama only; needs --job-dir and a sandbox target); empty: "+envUserModel)
		userURL       = fs.String(flagUserURL, "", "the address of the Ollama server of --user-model, never the target; empty: "+envUserModelURL)
		userSeed      = fs.Int64(flagUserSeed, 0, "the seed of the model user; not given: one is made and recorded in the job")
		userBudget    = fs.Int(flagUserBudget, 0, "the most characters of requests and answers of the model user in one trial; 0: no limit")
		userPrompt    = fs.String(flagUserPrompt, "", "a UTF-8 file with behaviour rules for the model user in place of the built-in ones; the job records its path and digest, not its text; empty: "+envUserPrompt)
		userTemp      = fs.Float64(flagUserTemperature, 0, "the temperature of the model user, 0 to 2; above 0 every repeat has its own seed, derived from --user-seed")
		personaFile   = fs.String(flagPersona, "", "a persona that replaces the persona of every spec, also of one with a persona_ref: a file, or account:NAME for the persona of that exact name in your account (--account; read once with your login, and the job keeps a snapshot of it); or a comma-separated list of files, account:NAME entries and as-written, with each of which every spec runs --k times (needs --job-dir; a list cannot name a path or an account persona with a comma; only a program that verifies its target offers it)")
		accountFlag   = fs.String(flagAccount, "", "the account whose persona an account:NAME entry of --persona names; empty: your active account (robotelos account use); not for resume")
		judgeName     = fs.String(flagJudgeModel, "", "a model that judges the specs with a judge criterion (Ollama only); advisory, it changes no verdict; it is sent the reply text and the effect inputs; empty: "+envJudgeModel)
		judgeURL      = fs.String(flagJudgeURL, "", "the address of the Ollama server of --judge-model, never the target; empty: "+envJudgeModelURL)
	)
	discoveryURL, configFile := new(string), new(string)
	if c.VerifyTarget {
		discoveryURL = fs.String("discovery-url", "", "the http address of the target's /.well-known/robotelos, for a gRPC target; the document must list the target's own address")
		configFile = fs.String(flagConfig, "", "a JSON file (robotelos.run-config/1) with recurring settings of the run: target, user model, judge model, profile, personas, k. "+
			"An argument beats the environment, which beats the file. The file holds no token; target.token_env must match ROBOTELOS_[A-Z0-9_]+. "+
			"It is trusted like the command line: it chooses the address the token is sent to. test resume does not take it. Not ROBOTELOS_CONFIG")
	}
	return func(ctx context.Context, args []string, stdout, stderr io.Writer) int {
		if positional {
			if len(args) > 1 {
				_, _ = fmt.Fprintln(stderr, c.Name+": give at most one path to specs")
				return c.Codes.Usage
			}
			if len(args) == 1 {
				*specs = args[0]
			}
		}
		// started is set once the arguments are accepted and the specs read: from then on an error
		// that follows a cancelled context is the cancellation, where the codes tell it apart.
		started := false
		// cancelled says whether a cancel left work undone that a verdict depends on. Until there is a report any cancel does; then the report says.
		cancelled := func() bool { return ctx.Err() != nil }
		var jobLock *trials.DirLock
		fail := func(format string, a ...any) int {
			_, _ = fmt.Fprintf(stderr, c.Name+": "+format+"\n", a...)
			if started && c.Codes.Cancelled >= 0 && cancelled() {
				return c.Codes.Cancelled
			}
			return c.Codes.Usage
		}
		if *configFile != "" {
			if err := applyRunConfig(fs, *configFile); err != nil {
				return fail("%v", err)
			}
		}
		user, userRulesText, err := userSettings(given, c, *userName, *userURL, *userPrompt, *userSeed, *userBudget, *userTemp)
		if err != nil {
			return fail("%v", err)
		}
		judging, err := judgeSettings(given, c, *judgeName, *judgeURL)
		if err != nil {
			return fail("%v", err)
		}
		judgeGiven := given(flagJudgeModel)
		personaGiven := given(flagPersona)
		entries, isList := personaList(*personaFile)
		if !personaGiven {
			entries = nil
		}
		matrix := isList || (c.resume && len(c.jobMatrix) > 0)
		switch {
		case personaGiven && !c.VerifyTarget:
			return fail("--persona is for robotelos test run")
		case *accountFlag != "" && !c.VerifyTarget:
			return fail("--account is for robotelos test run")
		case *accountFlag != "" && !slices.ContainsFunc(entries, isAccountEntry):
			return fail("--account names the account of a persona given as account:NAME in --persona; there is none")
		case personaGiven && *personaFile == "":
			return fail("--persona needs a file")
		case personaGiven && *sweep:
			return fail("--persona does not go with --sweep")
		case matrix && *jobDir == "":
			return fail("--persona with a list needs --job-dir")
		case matrix && (*baseline != "" || *latest || *storeDir != "" || *suite != ""):
			return fail("a persona matrix does not go with --baseline, --baseline-latest, --store or --suite: compare two matrix jobs with robotelos test diff")
		case user.Model != "" && *jobDir == "":
			return fail("--user-model needs --job-dir")
		case user.Model != "" && sameEndpoint(*url, user.URL):
			return fail("--user-model-url is the address of the target: the user model is never the target")
		case judging.name != "" && sameEndpoint(*url, judging.url):
			return fail("--judge-model-url is the address of the target: the judge model is never the target")
		case judgeGiven && *sweep:
			return fail("--judge-model does not go with --sweep")
		case *url == "" || *agent == "":
			return fail("--url and --agent are required")
		case (*specs == "") == (*catFile == ""):
			return fail("give the specs either as --specs, a directory, or as --catalog with --tier, not both and not neither")
		case (*catFile == "") != (*tier == ""):
			return fail("--catalog and --tier go together")
		case (*storeDir == "") != (*suite == ""):
			return fail("--store and --suite go together")
		case *latest && *storeDir == "":
			return fail("--baseline-latest needs --store and --suite")
		case *latest && *baseline != "":
			return fail("--baseline and --baseline-latest are two ways to choose the baseline; give one")
		case *tier != "" && *tier != catalog.TierSmoke && *tier != catalog.TierFull:
			return fail("--tier is smoke or full, not %q", *tier)
		case *transport != "" && *transport != dial.WebSocket && *transport != dial.GRPC && *transport != dial.SSE:
			return fail("--transport is ws, grpc or sse, not %q", *transport)
		case *profile != "" && *profile != evals.ProfileScripted && *profile != evals.ProfileLive:
			return fail("--profile is scripted or live, not %q", *profile)
		case *inspect != "" && !validInspectURL(*inspect):
			return fail("--inspect-url must be an http or https address with a host, not %q", *inspect)
		case *effects != "" && !validInspectURL(*effects):
			return fail("--effects-url must be an http or https address with a host, not %q", *effects)
		case *sweep && (*baseline != "" || *latest || *storeDir != ""):
			return fail("--sweep is its own measurement and does not go with --baseline, --baseline-latest or --store")
		case *sweepOut != "" && !*sweep:
			return fail("--sweep-out is for --sweep")
		case *evidence != "" && !evals.Evidence(*evidence).Valid():
			return fail("--evidence is L0, L1, L2, L3 or L4, not %q", *evidence)
		case *channel != "text" && *channel != "voice":
			return fail("--channel is text or voice, not %q", *channel)
		case *channel == "voice" && (*callerURL == "" || !validInspectURL(*callerURL)):
			return fail("--channel voice needs --caller-url, an http or https address with a host")
		case *channel == "text" && *callerURL != "":
			return fail("--caller-url is for --channel voice")
		case *env != "local" && *env != "dev" && *env != "stg" && *env != "prod":
			return fail("--environment is local, dev, stg or prod, not %q", *env)
		case *jobDir != "" && !c.VerifyTarget:
			return fail("--job-dir is for robotelos test run")
		case *jobDir != "" && (*sweep || *channel == "voice"):
			return fail("--job-dir holds runs of the text channel only: it does not go with --sweep or --channel voice")
		case *env == "prod":
			// The policy is a check only, with specs tagged prod-safe, as a synthetic account. No spec
			// carries that tag yet, so there is nothing that may run there.
			return fail("no spec is tagged prod-safe yet, so nothing may run against production")
		}
		var (
			budget     e2e.Budget
			budgets    e2e.Budgets
			haveBudget bool
		)
		if *budgetsFile != "" {
			raw, err := os.ReadFile(*budgetsFile)
			if err != nil {
				return fail("read the budgets: %v", err)
			}
			if budgets, err = e2e.ParseBudgets(raw); err != nil {
				return fail("%v", err)
			}
		}
		token := os.Getenv(*tokenEnv)
		if token == "" {
			return fail("the environment variable %s holds no token", *tokenEnv)
		}
		opts := e2e.Options{K: *k, Parallel: *parallel, Profile: *profile, Quiet: *quiet, FirstWait: *firstWait, Evidence: evals.Evidence(*evidence), ChannelName: *channel, Environment: *env}
		if *channel == "voice" {
			callerToken := os.Getenv(*callerEnv)
			if callerToken == "" {
				return fail("the environment variable %s holds no token for the voice caller", *callerEnv)
			}
			reach := *voiceURL
			if reach == "" {
				reach = *url
			}
			opts.Channel = &e2e.HTTPChannel{BaseURL: *callerURL, Token: callerToken, RobotelosToken: token, RobotelosURL: reach, RobotelosTransport: *transport, Language: *language, ListenFor: *listen}
		}
		var list []evals.Spec
		var refs map[string]string // the persona files of the specs with a persona_ref, by spec id
		switch {
		case *sweep && *catFile != "": // a sweep loads no persona
			list, err = loadTier(*catFile, *catRoot, *tier)
		case *sweep:
			list, err = e2e.LoadSpecs(*specs)
		case *catFile != "":
			list, refs, err = loadTierWithPersonas(*catFile, *catRoot, *tier)
		default:
			list, refs, err = e2e.LoadSpecsWithPersonas(*specs)
		}
		if err != nil {
			return fail("%v", err)
		}
		var acct *accountSet
		if !*sweep {
			if acct, err = lookupAccountPersonas(ctx, c, *accountFlag, entries); err != nil {
				if failed, ok := errors.AsType[*lookupFailed](err); ok {
					_, _ = fmt.Fprintf(stderr, "%s: %v\n", c.Name, failed)
					if ctx.Err() != nil && c.Codes.Cancelled >= 0 {
						return c.Codes.Cancelled
					}
					return c.Codes.Error
				}
				return fail("%v", err)
			}
		}
		var cast map[string]trials.Persona
		var castList []trials.MatrixPersona
		var resolvers map[string]personaResolver // of a matrix, by persona name
		switch {
		case *sweep:
		case matrix:
			if castList, resolvers, err = castMatrix(c, list, refs, entries, acct); err != nil {
				return fail("%v", err)
			}
		default:
			flagged := *personaFile
			if flagged == e2e.AsWritten {
				flagged = "" // no persona file
			}
			if cast, opts.Persona, err = castPersonas(c, list, refs, flagged, acct); err != nil {
				return fail("%v", err)
			}
		}
		acct.describe(stdout)
		started = true
		if *jobDir != "" {
			l, err := trials.Lock(*jobDir)
			if errors.Is(err, trials.ErrLocked) {
				_, _ = fmt.Fprintf(stderr, "%s: %v (exit %d)\n", c.Name, err, c.Codes.Locked)
				return c.Codes.Locked
			}
			if err != nil {
				return fail("%v", err) // not a lock held by another runner: the directory cannot be used
			}
			defer func() { _ = l.Release() }()
			jobLock = l
		}
		// envName is the environment this run is of: what the target states for robotelos test run, what
		// --environment says for robotelos-e2e.
		envName := *env
		var stateOf stated
		if c.VerifyTarget {
			expect := ""
			if given("environment") {
				expect = *env
			}
			st, err := verifyTarget(ctx, *url, *discoveryURL, expect, *k, *sweep)
			if err == nil && user.Model != "" {
				err = sandboxForModelUser(st, list)
			}
			switch {
			case err == nil:
			case isRefusal(err) || (ctx.Err() != nil && c.Codes.Cancelled >= 0):
				return fail("%v", err)
			default:
				_, _ = fmt.Fprintf(stderr, "%s: %v\n", c.Name, err)
				return c.Codes.Error
			}
			envName = st.Environment
			stateOf = st
			_, _ = fmt.Fprintf(stdout, "target states environment %s, effects %s\n", st.Environment, effectsText(st))
		}
		if *budgetsFile != "" {
			budget, haveBudget = budgets.For(envName)
		}
		opts.Environment = envName
		var (
			base     e2e.Report
			store    reportstore.Store
			storeKey reportstore.Key
			haveBase = *baseline != ""
		)
		if *storeDir != "" {
			var err error
			if store, err = reportstore.NewFile(*storeDir, time.Now); err != nil {
				return fail("%v", err)
			}
			storeKey = reportstore.Key{Suite: *suite, Profile: cmp.Or(*profile, "none") + "-" + envName, Channel: *channel}
			if err := storeKey.Validate(); err != nil {
				return fail("%v", err)
			}
		}
		if *latest {
			_, raw, err := store.Latest(ctx, storeKey)
			switch {
			case errors.Is(err, reportstore.ErrNotFound):
				_, _ = fmt.Fprintf(stdout, "no earlier report of %s/%s/%s in the store; nothing to compare with\n", storeKey.Suite, storeKey.Profile, storeKey.Channel)
			case err != nil:
				return fail("read the latest report: %v", err)
			default:
				if base, err = e2e.DecodeReport(raw); err != nil {
					return fail("%v", err)
				}
				haveBase = true
			}
		}
		if *baseline != "" {
			var err error
			if base, err = readBaseline(*baseline); err != nil {
				return fail("%v", err)
			}
		}

		if *sweep {
			target := e2e.Target{Transport: *transport, URL: *url, Token: token, Agent: *agent, InspectURL: strings.TrimRight(*inspect, "/"), EffectURL: strings.TrimRight(*effects, "/")}
			rep, err := e2e.Sweep(ctx, target, list, opts, e2e.DefaultPerturbations())
			if err != nil {
				return fail("%v", err)
			}
			printSweep(stdout, rep)
			for _, s := range list {
				if s.PersonaRef != "" {
					_, _ = fmt.Fprintf(stdout, "%s: UNRUNNABLE in a sweep: it has persona_ref, which a sweep does not load\n", s.ID)
				}
			}
			if *sweepOut != "" {
				b, err := e2e.EncodeSweep(rep)
				if err != nil {
					return fail("%v", err)
				}
				if err := os.WriteFile(*sweepOut, b, 0o600); err != nil {
					return fail("write the sweep report: %v", err)
				}
			}
			return exitCode(c.Codes, rep.Baseline.Metrics, false, false, false, ctx.Err() != nil)
		}
		runTarget := e2e.Target{Transport: *transport, URL: *url, Token: token, Agent: *agent, InspectURL: strings.TrimRight(*inspect, "/"), EffectURL: strings.TrimRight(*effects, "/")}
		// A cancel while a model opens is the cancellation, not an error of the model.
		openFailed := func(err error) int {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", c.Name, err)
			if ctx.Err() != nil && c.Codes.Cancelled >= 0 {
				return c.Codes.Cancelled
			}
			return c.Codes.Error
		}
		if opts.Judge, err = judging.open(ctx, c); err != nil {
			return openFailed(err)
		}
		if opts.Judge != nil {
			_, _ = fmt.Fprintf(stdout, "judge model %s (advisory: it changes no verdict)\n", judging.name)
		}
		var report e2e.Report
		if *jobDir != "" {
			tc := trials.Config{
				Dir: *jobDir, Specs: list, Target: runTarget, Options: opts, Lock: jobLock,
				Fresh: trials.Statement{Environment: stateOf.Environment, Effects: stateOf.Effects},
				Job: trials.Job{
					Source:    jobSource(*specs, *catFile, *catRoot, *tier),
					Target:    trials.JobTarget{DiscoveryURL: *discoveryURL, TokenEnv: *tokenEnv},
					Statement: trials.Statement{},
					UserModel: user,
					Personas:  cast,
					// What the job records of the judge; its verdicts are in the attempts.
					JudgeModel: judging.name,
					JudgeURL:   judging.url,
					Matrix:     castList,
				},
			}
			var users userFactory
			if user.Model != "" {
				if users, err = modelUsers(ctx, c, user, userRulesText); err != nil {
					return openFailed(err)
				}
				_, _ = fmt.Fprintf(stdout, "user model %s, seed %d\n", user.Model, *user.Seed)
			}
			tc.Trial = func(persona string, repeat int, o e2e.Options) e2e.Options {
				if resolvers != nil {
					o.Persona = resolvers[persona]
				}
				if users != nil {
					o.SimulatedUser = users(repeat)
				}
				return o
			}
			var err error
			if c.resume {
				report, err = trials.Resume(ctx, tc)
			} else {
				report, err = trials.Start(ctx, tc)
			}
			if err != nil {
				if _, ok := errors.AsType[*trials.Refusal](err); ok {
					return fail("%v", err)
				}
				_, _ = fmt.Fprintf(stderr, "%s: %v\n", c.Name, err)
				return c.Codes.Error
			}
			_, _ = fmt.Fprintf(stdout, "job directory %s\n", *jobDir)
		} else {
			report = e2e.Run(ctx, runTarget, list, opts)
		}
		printReport(stdout, report)
		budgetFailed := false
		if *budgetsFile != "" {
			switch {
			case !haveBudget:
				_, _ = fmt.Fprintf(stdout, "no budget for %s in %s\n", envName, *budgetsFile)
			case len(budget.Check(report)) == 0:
				_, _ = fmt.Fprintf(stdout, "within the budget of %s\n", envName)
			default:
				budgetFailed = true
				for _, v := range budget.Check(report) {
					_, _ = fmt.Fprintf(stdout, "BUDGET (%s): %s\n", envName, v)
				}
			}
		}
		if *out != "" {
			b, err := e2e.EncodeReport(report)
			if err != nil {
				return fail("%v", err)
			}
			if err := os.WriteFile(*out, b, 0o600); err != nil {
				return fail("write the report: %v", err)
			}
		}
		if store != nil {
			b, err := e2e.EncodeReport(report)
			if err != nil {
				return fail("%v", err)
			}
			// A report with every verdict is kept even when the judging was cancelled; a cancelled one is not: it would be the next baseline.
			keep := ctx
			if !report.Cancelled {
				keep = context.WithoutCancel(ctx)
			}
			meta, err := store.Put(keep, storeKey, b)
			if err != nil {
				return fail("keep the report: %v", err)
			}
			_, _ = fmt.Fprintf(stdout, "kept as %s\n", meta.ID)
		}
		cancelled = func() bool { return report.Cancelled }
		if !haveBase {
			return exitCode(c.Codes, report.Metrics, false, false, budgetFailed, report.Cancelled)
		}
		tolerance := e2e.Tolerance{Failed: *tolFailed, Errors: *tolErrors, Unrunnable: *tolUnrun, Incomplete: *tolIncomplete, ReplyP95Pct: *tolReply, StageP95Pct: *tolStage}
		if haveBudget {
			tolerance = budget.Tolerance(tolerance)
		}
		regs := e2e.Compare(base, report, tolerance)
		if len(regs) == 0 {
			_, _ = fmt.Fprintln(stdout, "no regression against the baseline")
			return exitCode(c.Codes, report.Metrics, true, false, budgetFailed, report.Cancelled)
		}
		for _, r := range regs {
			_, _ = fmt.Fprintln(stdout, "REGRESSION: "+r)
		}
		return exitCode(c.Codes, report.Metrics, true, true, budgetFailed, report.Cancelled)
	}
}

// readBaseline reads the report of --baseline. One of a cancelled run lacks results and is refused.
func readBaseline(path string) (e2e.Report, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return e2e.Report{}, fmt.Errorf("read the baseline: %w", err)
	}
	report, err := e2e.DecodeReport(raw)
	if err != nil {
		return e2e.Report{}, fmt.Errorf("decode the baseline %s: %w", path, err)
	}
	if report.Cancelled {
		return e2e.Report{}, fmt.Errorf("the baseline %s is of a run that was cancelled and is not complete: finish its job with robotelos test resume, or make a new report", path)
	}
	return report, nil
}

func printReport(w io.Writer, r e2e.Report) {
	m := r.Metrics
	_, _ = fmt.Fprintf(w, "target %s, agent %s, profile %q, evidence %q, channel %s, k=%d\n", r.Target, r.Agent, r.Profile, string(r.Evidence), cmp.Or(r.Channel, "text"), r.K)
	for _, s := range r.Specs {
		passed, notChecked, notApplicable := 0, 0, 0
		verdict := evals.VerdictPass
		for _, run := range s.Runs {
			notChecked += len(run.Skipped)
			notApplicable += len(run.NotApplicable)
			if run.Verdict.Passed() {
				passed++
			}
			verdict = worse(verdict, run.Verdict)
		}
		id := s.ID
		if s.Persona != "" {
			id += " [" + s.Persona + "]"
		}
		_, _ = fmt.Fprintf(w, "%-10s %-28s %d of %d runs passed, %d criteria not checked, %d not applicable\n", label(verdict), id, passed, len(s.Runs), notChecked, notApplicable)
		if slices.ContainsFunc(s.Runs, func(run e2e.RunResult) bool { return run.CallNotRun }) {
			_, _ = fmt.Fprintln(w, "        note: the call part of the spec was not run, over text there is only the conversation: use --channel voice")
		}
		for _, run := range s.Runs {
			if run.Error != "" {
				_, _ = fmt.Fprintf(w, "        error: %s\n", run.Error)
			}
			for _, f := range run.Findings {
				if !f.Pass {
					_, _ = fmt.Fprintf(w, "        %s: %s\n", f.Criterion.Kind, f.Detail)
				}
			}
			for _, j := range run.Judge {
				// The reason is the model's text: it is put on one line.
				_, _ = fmt.Fprintf(w, "        judge (advisory) %s: %s: %s\n", j.Rubric, j.Verdict, strings.Join(strings.Fields(j.Reason), " "))
			}
		}
	}
	if m.Replies > 0 {
		_, _ = fmt.Fprintf(w, "time to the first answer over %d answered turns: P50 %d ms, P95 %d ms, P99 %d ms\n", m.Replies, m.ReplyP50MS, m.ReplyP95MS, m.ReplyP99MS)
	}
	for _, name := range e2e.StageNames {
		if st, ok := m.Stages[name]; ok {
			_, _ = fmt.Fprintf(w, "stage %-19s P50 %d ms, P95 %d ms, P99 %d ms over %d utterances\n", name, st.P50MS, st.P95MS, st.P99MS, st.N)
		}
	}
	if r.Channel == "voice" {
		_, _ = fmt.Fprintf(w, "mean word error rate of the speech: %.3f over %d spoken utterances\n", m.MeanWER, m.Utterances)
		if m.Failed > 0 {
			_, _ = fmt.Fprintf(w, "failed voice runs: %d put down to the recognizer, %d to the agent, %d unattributed\n", m.FailedRecognizer, m.FailedAgent, m.FailedUnattributed)
		}
	}
	what := "specs"
	if len(r.Personas) > 0 {
		printPersonas(w, r.Personas)
		what = "spec and persona pairs"
	}
	_, _ = fmt.Fprintf(w, "%d of %d %s passed in every run; %d runs, %d failed, %d incomplete, %d unrunnable, %d could not be made\n",
		m.PassK, m.Specs, what, m.Runs, m.Failed, m.Incomplete, m.Unrunnable, m.Errors)
}

// worse is the more serious of two verdicts of one spec: a technical error hides what the other
// runs say, then a fail, then a run that proved nothing, then one that could not judge a required
// criterion. A verdict this reader does not know ranks above all: it is never taken for a pass.
func worse(a, b evals.Verdict) evals.Verdict {
	if severity(b) > severity(a) {
		return b
	}
	return a
}

func severity(v evals.Verdict) int {
	switch v {
	case evals.VerdictPass:
		return 0
	case evals.VerdictIncomplete:
		return 1
	case evals.VerdictUnrunnable:
		return 2
	case evals.VerdictFail:
		return 3
	case evals.VerdictTechnicalError:
		return 4
	}
	return 5
}

func label(v evals.Verdict) string {
	if v == evals.VerdictTechnicalError {
		return "ERROR"
	}
	return string(v)
}

func validInspectURL(raw string) bool {
	u, err := neturl.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// loadTier reads the catalog and the specs of one of its tiers.
func loadTier(file, root, tier string) ([]evals.Spec, error) {
	files, err := tierFiles(file, tier)
	if err != nil {
		return nil, err
	}
	return e2e.LoadSpecFiles(root, files)
}

// loadTierWithPersonas is loadTier and the persona files of the specs, by spec id.
func loadTierWithPersonas(file, root, tier string) ([]evals.Spec, map[string]string, error) {
	files, err := tierFiles(file, tier)
	if err != nil {
		return nil, nil, err
	}
	return e2e.LoadSpecFilesWithPersonas(root, files)
}

// tierFiles are the spec files of a tier of the catalog.
func tierFiles(file, tier string) ([]string, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("read the catalog: %w", err)
	}
	c, err := catalog.Parse(raw)
	if err != nil {
		return nil, err
	}
	files := c.Specs(tier)
	if len(files) == 0 {
		return nil, fmt.Errorf("the tier %s of the catalog selects no spec", tier)
	}
	return files, nil
}

func printSweep(w io.Writer, r e2e.SweepReport) {
	_, _ = fmt.Fprintf(w, "%-16s pass rate %5.1f%%  [%5.1f%% to %5.1f%%]  %d runs\n", "unperturbed", 100*r.BaselineRate, 100*r.BaselineLow, 100*r.BaselineHigh, r.Baseline.Metrics.Runs)
	for _, e := range r.Entries {
		note := ""
		if e.Significant {
			note = "  FALL"
		}
		_, _ = fmt.Fprintf(w, "%-16s pass rate %5.1f%%  [%5.1f%% to %5.1f%%]  fall %+5.1f points%s\n", e.Name, 100*e.Rate, 100*e.Low, 100*e.High, 100*e.Drop, note)
	}
	if r.Worst != "" {
		_, _ = fmt.Fprintf(w, "the system takes %q worst\n", r.Worst)
	} else {
		_, _ = fmt.Fprintln(w, "no fall is more than the luck of the runs")
	}
}
