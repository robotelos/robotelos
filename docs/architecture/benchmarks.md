# Benchmarks

> Status: IMPLEMENTED | 2026-11-25 | Verified by existence: the Makefile targets `bench-save` and `bench-compare`, `scripts/bench.ps1`. The baseline numbers are measurements of their date and were not rerun. Measurement of models and load: `docs/architecture/measurement-design.md`.

How to measure the delivery path, so that a change can show that it made things better. Status: the in-process benchmarks
exist; the PostgreSQL baseline is below, the load measurement is planned (last section). Background: `realtime-delivery-design.md`.

## What is measured, and why counts come first

A time moves with the load of the machine, the clock and the garbage collector. A count of what the code does does not. The
benchmarks therefore report counts next to time, and the counts are the main evidence:

| Metric | Meaning |
|---|---|
| `views/event`, `views/event/sub` | Store reads that one committed event costs, in total and per following connection. |
| `views/frame` | The same for one ephemeral frame. |
| `views/op` | Store reads of a command nobody follows. |
| `sec/op` | Time from the command to the last delivery (delivery benchmarks), or per command. |
| `p99-ns` | 99th percentile of that time per event. Only meaningful where the clock is fine (see limits). |
| `B/op`, `allocs/op` | Allocation of the whole process, the in-process test clients included. Compare before and after; do not read it as the server's own cost. |

A test, `TestDeliveryReadsStayWithinCeiling`, turns the read count into a gate: reads per event and subscription must stay
under a ceiling, and every follower must receive every event exactly once. The ceilings describe today's delivery with a
margin. When the delivery gets cheaper, **lower** them in the same change.

## Running

With `make`:

```bash
make bench                                  # run all, print
make bench-save NAME=before                 # run and keep bench/before.txt
make bench-compare OLD=before NEW=after     # benchstat of the two
make bench BENCH=DeliveryReads BENCHCOUNT=3 # a subset, fewer runs
```

On Windows without `make`:

```powershell
pwsh scripts/bench.ps1 -Save before
pwsh scripts/bench.ps1 -Save after
pwsh scripts/bench.ps1 -Old before -New after
```

`bench/` is ignored by git. The default is ten runs of one second each: `benchstat` needs at least six samples per benchmark to
state a confidence interval, and says "~" when a difference is within the noise. A run takes about a minute.

Rules for a comparison that holds up:

- Run `before` and `after` on the same machine, one after the other, with nothing else running.
- Use the same `-count`, and do not compare a run of 3 with a run of 10.
- Trust a difference only when `benchstat` shows a p-value below 0.05, and a count only when it moves by more than the
  ceiling of the test.
- Change one thing between the two runs.

## Reading a result

```text
                            │ before │            after             │
DeliveryReads/subs=100-20    669.8µ ± 15%   410.1µ ± 8%   -38.77% (p=0.002 n=10)
```

The first number is the median, `±` is the spread, `p` the chance that the difference is noise, `n` the runs. "~" means no
difference that can be told from noise.

## Profiling a benchmark

Profiles say why something costs what it costs. They are written by `go test` for one package:

```bash
go test ./protocol/server/ -run '^$' -bench DeliveryReads/subs=100 -benchtime 5s -cpuprofile cpu.out -memprofile mem.out -mutexprofile mutex.out -blockprofile block.out
```

```bash
go tool pprof -http=:8080 cpu.out
```

Use `mem.out` with `-sample_index=alloc_space` for allocation. The mutex and block profiles show where goroutines wait for a
lock or a channel; they matter most for the feed work. `-trace trace.out` and `go tool trace trace.out` show the goroutine
timeline and garbage-collection pauses. Keep profiles out of git.

## OpenTelemetry

Benchmarks do not export traces: a tracer changes the time it measures. What they share with production is the **metrics**:
the server records `robotelos.stream.delivery.lag`, `robotelos.store.operation.duration`, `robotelos.listen.wakeups` and others through
OpenTelemetry. A benchmark that needs one reads it from a `sdkmetric.ManualReader` (the pattern of `agentcall_test.go`) and
passes it on with `b.ReportMetric`, so that a benchmark and a production dashboard name the same quantity.

## Limits of the current benchmarks

- **memstore, one process.** The memstore wakes waiters by channel. The 2 s idle poll and the global notification of the
  PostgreSQL store are not measured. The read counts are the same code path as with PostgreSQL, but a read there costs a
  round trip.
- **Windows clock.** Go's monotonic clock on Windows advances in steps of about half a millisecond, so a single delivery of
  a few tens of microseconds reads as 0 or 0.5 ms. `sec/op` is an average and is fine; `p99-ns` is a tail estimate there.
  On Linux it is accurate.
- **In-process clients** share the process and the garbage collector with the server, which lifts allocations and times.
- **Exactly two reads per event and subscription** is the result of an event that arrives while the subscription waits: one
  read for the frames, one to look again at the head. Events that arrive faster than a subscription reads are batched, so a
  burst costs fewer reads. The benchmark waits for each delivery, which is the unbatched case.

## Baseline (2026-11-14, memstore, i5-13600K, 6 runs of 1 s)

| Benchmark | sec/op | views per event (or frame) | allocs/op |
|---|---|---|---|
| DeliveryReads, 1 connection | 124 µs ± 6% | 2 | 191 |
| DeliveryReads, 10 connections | 270 µs ± 15% | 20 | 531 |
| DeliveryReads, 100 connections | 670 µs ± 15% | 200 | 3 870 |
| EphemeralFanout, 1 connection | 7 µs ± 53% | 1 | 23 |
| EphemeralFanout, 10 connections | 35 µs ± 14% | 1 | 118 |
| EphemeralFanout, 100 connections | 235 µs ± 6% | 1 | 1 041 |
| SubmitMessage, nobody follows | 116 µs ± 12% | 0 | 150 |

Reading: a committed event costs two store reads for every connection that follows it, so reads grow linearly with
subscribers. An ephemeral frame costs one read, independent of the number of clients (the membership read of
`deliverLocal`). Allocation grows linearly with the connections. These are the numbers the feed (D1, D3) has to beat: the
target is reads per event that do not depend on the number of subscribers.

## Baseline on PostgreSQL (2026-11-15, postgres:17.6-alpine in Docker, i5-13600K, 2 runs of 100 events)

Benchmarks: `runtime/dataplane/conversations/postgres/delivery_bench_integration_test.go` (tag `integration`, database from
`ROBOTELOS_TEST_DATABASE_URL`). One server process, application pool of 60 connections, cross-process notification on. A pgx
tracer counts the statements the pool sends; a transaction is one `BEGIN`. Two runs only, so no benchstat interval.

| Benchmark | sec/op | statements | transactions |
|---|---|---|---|
| Delivery, 1 connection | 18 to 20 ms | 37 per event | 5.2 per event |
| Delivery, 10 connections | 48 to 49 ms | 219 per event (21.9 per connection) | 41.7 per event |
| Delivery, 100 connections | 141 to 171 ms | 2 016 per event (20.2 per connection) | 401 per event |
| Idle, 10 connections | | 1.6 to 2.0 per second per connection | 4 to 5 per second |
| Idle, 100 connections | | 2.0 per second per connection | 50 per second |
| Idle, 1000 connections | | 0.9 to 1.1 per second per connection | 213 to 281 per second |

Per event: exactly one `pg_notify` statement, and no wake-up had to be found by the 3 s poll (`poll-wakeups/event` is 0 in
all runs).

Reading:

- A committed event costs about 20 statements and 4 transactions for each connection that follows it, linear in
  subscribers. Each store read on PostgreSQL is a transaction of `BEGIN`, `set_config`, `SELECT` and `ROLLBACK`, which is
  why the two reads of the memstore baseline become four transactions here. At 100 connections one event is 400
  transactions on the database. This is the number the feed (D1, D3) must make independent of the subscribers.
- An idle connection costs one transaction (four statements) every 2 s, the poll. 100 idle connections are 50
  transactions per second, 1000 are about 500 per second in theory. The measured 213 to 281 at 1000 means the 60-connection
  pool did not keep up inside the window, so that figure is a lower bound, not a rate.
- Two processes on one database: the second process, with no subscriber for the conversation, is woken twice for each
  event (`wakeups/event` is 2.0). One wake-up is for the conversation channel and one for the turn channel, since both are
  on the single `robotelos` channel. Sharded, interest-based channels (D2) would take this to zero.
- Not confirmed: the earlier stall of one delivery with the poll off was not reproduced with a 3 s poll. The wake-up
  counter shows the poll never fired in 600 events, so a dropped notification is still a hypothesis, not a finding. Do not
  cite it as a defect.

Limits: one machine, the database and the clients share its CPU; the pool is fixed at 60; the Docker network adds a
fraction of a millisecond per statement, so `sec/op` is for comparison between changes only.

## Next measurements

1. **Several processes with subscribers in both.** The wake-up count above has no subscriber in the second process; measure
   the split of a conversation across two processes.
2. **A larger pool at 1000 idle connections**, to separate the pool limit from the poll rate.
3. **Load test over the real transport.** `robotelos-load` exists for the in-process server (below). It still has to run over
   WebSocket and gRPC against a deployed build and read the server's `robotelos.stream.delivery.lag`; it is the only measure of
   latency under contention. Design and plan: `measurement-design.md`.

## Load test (`robotelos-load`)

```bash
go run ./cmd/robotelos-load --followers 100 --events 300 --warmup 30 --interval 5ms --bench load.txt
```

It starts a server in this process on the memstore, subscribes the followers to one conversation, sends numbered events at a
fixed interval and writes a JSON result to stdout. Latency is taken from the **intended** send time, so a stalled command
shows in the events behind it. Every follower must see every event once and in order. `--bench` appends one line in Go
benchmark format, so that `benchstat` can compare runs: collect at least six runs per build and compare the two files.

| Exit | Meaning |
|---|---|
| 0 | Clean run, objective met (`--slo-p99`, if given). A run whose generator fell behind its schedule also exits 0, with a warning and `"usable": false`: its numbers are inconclusive. |
| 1 | An event was lost, repeated or reordered, a connection failed, the objective was missed, or the run could not be carried out. |
| 2 | Bad arguments. |

These are the codes without `--out`; with it see "Records, targets and exit codes" below.

### Records, targets and exit codes

`robotelos-load` is a developer tool: it has no parity in the CLI, MCP or UI.

With `--out DIR` (relative to the working directory; a suite always needs it) the tool writes a run record per case, or one for a
single run, as `DIR/<run_id>/` (`run.json`, `report.md`, `all.txt`, `runs/`), beside the suite's own files. The exit status is
then that of the record, not the table above:

| Exit | Record | Meaning |
|---|---|---|
| 0 | PASS | |
| 1 | FAIL | An event was lost, repeated or reordered, an error was counted, or `--slo-p99` was missed. |
| 2 | none | Bad arguments, including a token of under 8 bytes, which could not be redacted. |
| 3 | INCOMPLETE | The generator fell behind (single run), a suite case has under 3 usable runs, or the cleanup of an external server is unknown. |
| 4 | TECHNICAL_ERROR | The run could not be carried out. |
| 5 | cancelled | Ctrl-C. |

A suite returns its worst case, in the order cancelled, FAIL, technical error, incomplete, pass.

`--target NAME` reads a target from `~/.robotelos/stress-targets.yaml`, `ROBOTELOS_STRESS_TARGETS` or `--targets FILE`; the example is
`stress/targets.example.yaml`. The file holds no secret, only names of variables and token files. Flags override the file; with
another `--url` or `--grafana-url` than the file's, the token and `disposable` of the file are not used. Give the `--transport`
that matches the url. `--environment NAME` says what the target is expected to be (`kind` is its own name) and overrides the
file. `disposable: true` marks a throwaway server (local, kind): the run may leave its data there and still pass; it is refused
for `dev`, `stg` and `prod`. Without it a run against `--url` is INCOMPLETE.

A token goes over plain `http` or `ws` to a loopback address only, with or without `--out`; gRPC is plaintext, so a gRPC target
with a token must be loopback.

### Judging a run

`--judge` judges the run, or each case of a suite, by the queries of `stress/queries.json` and the baseline
`stress/baselines/<env>/<suite>[/<agent>]/<case>.json` (for a single run both names are the scenario; the `<agent>`
directory is there only for an agent other than `mock`). It needs `--url`, `--out`, a
Grafana (`--grafana-url` or the target file) and an environment (`--environment` or the target file). `--stress-dir` (default
`stress`, from the working directory) holds the queries and baselines. Without a baseline the verdict is INCOMPLETE (3) and
the record still holds the values. A Grafana that cannot be asked is a technical error (4). The Grafana token comes from the
target file's `token-env` or `token-file`, or `ROBOTELOS_GRAFANA_TOKEN`; the local stack needs none.

The server must export its metrics to the Prometheus of that Grafana at least every 5 s and serve nobody else during the run.
Each case takes at least 105 s (a warm-up, 30 s quiet, a window of 60 s or the load if longer, 15 s quiet).

**Smoke send intervals.** `fanout-followers-2` and `many-conversations-2` send every 100 ms. The generator sends one command
at a time, so the interval must be longer than one send (about 25 ms on the machine used). At 2 ms and 3 ms every local run
was "generator not usable". Parameters are part of the benchmark name, so the names of these two cases changed and older
results do not compare.

**Usability limit.** A run is usable only if the generator stayed within 5 ms of its schedule, in every environment,
transport and suite. The earlier limit of 1 ms was close to normal timer jitter. Indicative figures (one Windows
development machine, single runs, 100 ms send interval, raw records not kept in the repository): on a quiet machine 3 of
80 paced runs were above 1 ms (max 1.37 ms, median 0.67 ms); with other builds and tests running, 9 of 40 fanout runs were
above 1 ms, 7 of them above 5 ms. Records judged under the 1 ms limit keep their recorded verdict: they are not judged
again, so rerun them. 5 ms is half of the default `--interval` of 10 ms and a full interval in the documented 5 ms runs, so
at such rates "usable" is a weak claim.

**Confirming a slow timing.** A timing query above its limit is not yet a FAIL. After all cases are judged, each case with such
a timing is run twice more as a whole (warm-up, quiet, annotation, the same `--runs`, its own window), so a slow case adds at
least 2 x 105 s. The timing is FAIL only when the median of the three values is above the same limit; otherwise it is PASS with
the reason "above the limit once, not confirmed" and the three values. A count is never confirmed. Only the slow timings are
re-judged; every other result keeps its first value.

- A repetition without a value for the timing leaves it NOT_JUDGED (INCOMPLETE); a query error or an unreachable Grafana in a
  repetition is a technical error.
- A repetition that fails or is cancelled, or a suite that ended early, ends all further confirmations. Every slow timing left
  unconfirmed is NOT_JUDGED, never FAIL; the records are still written.
- Lost, duplicated or failed messages, a missed objective, an unusable generator, an error or a cancel in a repetition count in
  the verdict of the case, with the reason prefixed "repetition N:".
- `run.json` holds `repetitions` (window, metrics, generator, cancelled, error) and `confirmation` (the repetition values and
  the median) on the query result; `value` stays that of the first run. The results of the repetitions are
  `runs/repeat<k>.<n>.json` in the record. They are in no `all.txt`, `--bench` file or stdout output, so every case keeps its
  number of benchmark samples. `--cpuprofile`, `--mutexprofile`, `--memprofile` and `--pprof-url` cover the first run only.

**Grafana links.** Every finding of a judged run, that is a result that is FAIL or NOT_JUDGED, gets links into the Grafana the
run was judged with, over the window of the first run. PASS and NOT_APPLICABLE results get none. They are in `run.json`
(`links.explore`, `links.run_traces`, `links.traces` on the query result), in the "Findings" of `report.md` and on stderr.

- `explore` is the query exactly as asked, in Explore, evaluated at the same time, so the instant value shown is the judged one.
- `run_traces` is a Tempo search for the request spans that carry the run id (baggage member `robotelos.load.run.id`, set per case by the load tool) and, below them, the spans of the series. It needs a valid run id. The store spans of a turn are in their own trace (issue 126) and are not found by it. The judge's warm-up is untagged; the warm-up events of a scenario are tagged. The link text is tested; the Tempo result is not verified live.
- `traces` is a Tempo search for the spans of the series over the time window, for queries that declare it in `queries.json`:
  `"trace": {"span": "robotelos.store.{robotelos_store_operation}", "except": ["claim_turn"]}` (`claim_turn` has no spans). A timing
  with a baseline it is compared with searches only spans slower than its limit. There is no trace link when a label of the span
  is missing (also for a series that only the baseline has), excepted or not a plain name (`A-Za-z0-9_.`). The `trace` block is
  not part of the query hash.
- Trace links need exactly one Tempo datasource; otherwise the record has a warning. Links change no verdict and no exit code,
  and baselines never hold them.
- The address is the Grafana address of the run without user, query and fragment.

A throwaway local stack, on Windows or with `pwsh` (needs Docker and Go; ports in the script's header):

```powershell
powershell -NoProfile -File scripts/judged-stack.ps1          # stays in the foreground; Ctrl-C ends the gateway
powershell -NoProfile -File scripts/judged-stack.ps1 -Stop    # removes the containers, data and generated tokens
```

It starts PostgreSQL and the pinned `grafana/otel-lgtm` (Compose project `robotelos-judged`), migrates, and runs the gateway with
the mock agent, `OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318`, `OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf`,
`OTEL_METRIC_EXPORT_INTERVAL=5000` and a generated token file. It prints the `robotelos-load` command to run in a second window.

**The goal agent with a local Ollama** (opt-in; the default stays the mock):

```powershell
powershell -NoProfile -File scripts/judged-stack.ps1 -Agent goal   # -OllamaUrl, -Interpreter, -Narrator change the defaults
```

Before any container starts, the script asks `<OllamaUrl>/api/tags` (default `http://127.0.0.1:11434`) and stops if Ollama is
not reachable or lacks the interpreter (default `qwen3:8b`) or the narrator (default `gemma4:12b`), naming the `ollama pull`
to run. The gateway then serves the goal agent under the id `concierge` instead of the mock, with
`ROBOTELOS_MODELS_PROVIDER=ollama`; leftover `ROBOTELOS_MODELS_AZURE_*` and `ROBOTELOS_MODELS_DIGEST_KEY` values are removed
from the script's process. Only the gateway role runs: the interpreter and narrator work inside its turn. Runs the goal agent submits to the engine are not executed, because no engine role runs here; the load run measures the conversation turns, not those runs. Because `--agent` is
refused with `--suite`, the printed command is a single run (`--agent concierge --scenario fanout`), not the smoke suite.
`fanout` sends many messages and each may queue a goal turn on Ollama, so start with a short run (small `-events` and
`-warmup`). The goal agent reads `-OllamaUrl`, `-Interpreter` and `-Narrator` when given, else `ROBOTELOS_MODELS_OLLAMA_URL`,
`ROBOTELOS_MODELS_INTERPRETER` and `ROBOTELOS_MODELS_NARRATOR` when set, else the defaults. The
models dashboard only fills with this agent; with the mock no model is called.

**Slowing one store operation on purpose**, to see that a regression is found:

```powershell
powershell -NoProfile -File scripts/judged-stack.ps1 -StoreDelay "update=250ms"
```

The script then builds the gateway with `-tags devtools` and sets `ROBOTELOS_DEVTOOLS_STORE_DELAY=<view|update|create>=<duration>`
(above 0, at most 10 s; anything else stops the start, a set value is logged as a warning). The wait is inside the span and the
recorded duration of the operation, and a cancelled wait counts as a store error of kind `other`. A release build has no code
for it and ignores the variable. Without `-StoreDelay` the script builds as before and clears the variable.

**Give slowed runs their own `--out` directory** (`stress-runs-slowed`, which git ignores and the script prints), never one whose runs
become a baseline, nor one below it: `--accept-baseline` reads every `run.json` below its directories, and a record does not say
that its server was slowed.

**Accepting a baseline.** Run the same case six times or more, each as a **separate invocation** with `--judge` (`--runs 6` of a
suite gives one record per case, not six). Before there is a baseline each run is INCOMPLETE; that is expected. Then:

```bash
robotelos-load --accept-baseline stress-runs          # every flag before the directories; add --stress-dir if it is not ./stress
```

It reads every `run.json` below the directories, asks no server, groups the records by environment, suite, case and agent, and writes
`<stress-dir>/baselines/<env>/<suite>[/<agent>]/<case>.json`: per query and label set the median, minimum, maximum and number of runs,
with the query hash, the commit and the load. Review and commit the files like code. It takes no flag but `--stress-dir`.
Exit status: 0 written, 1 refused (or not readable or writable), 2 bad arguments.

The **load** is part of a baseline: scenario, scenario parameters, warm-up, `--runs` of the suite (1 for a single run),
transport and agent; not `--drain` or the seed. A run of another load, or a baseline without one, is INCOMPLETE. A record or
baseline written before loads named their agent has no `agent` and reads as `mock`.

**Agent.** A single run creates its conversations with `--agent NAME` (default `mock`). An agent other than `mock` needs `--url`
or `--targets` with `--target`, because the server the tool starts itself has only the mock; a server that does not know the agent fails the
run, which never falls back to `mock`. `--agent` is refused with `--suite`: a suite takes the agent of its cases, and the built-in suites run `mock`. The baseline of
an agent other than `mock` is its own file in an `<agent>` directory beside the files of the mock, so a run of one agent is
never compared with the baseline of another. The name is 1 to 64 of `A-Z a-z 0-9 _ -`, dots only inside, not ending in
`.json` and not a Windows device name.

When anything is refused, **no** file is written, and every refusal is printed with the path of the record:

- another schema, a duplicate run id, or fewer than six records of a case;
- records of one case with different loads, commits or sets of label sets;
- a record without a commit or from a dirty tree, or without load, window or queries (records older than this feature);
- an applicable query that is missing, whose hash is not that of the current `queries.json`, that has no value, that has an
  error or could not reach the backend, or that is FAIL;
- a slow timing that was not confirmed one way or the other (a confirmation whose status is not PASS), or a repetition that
  would not pass: metric failures, a missed or unmeasured objective, an unusable generator, an error or a cancel;
- a run with an error, cancelled, with an unusable generator, with the cleanup not done or leftovers, with a failed or not
  judged oracle rule, fuzz crashers, metric failures, or a missed or unmeasured objective;
- no usable environment, suite or case name.

A query that is NOT_JUDGED because there was nothing to compare with (no baseline, fewer than six runs in it, another load, a
changed query, a series the baseline lacks) does not block. A series that the old baseline has and the run lacks does: it has
no value.

A record whose slow timing was **not confirmed** (PASS) is accepted, because refusing it would cut off the high end of the
sample and let a baseline shrink. Only its first value enters the baseline, never those of the repetitions, and the command
prints a note naming each such record and query.

**Replacing a baseline.** Accepting overwrites the file. After an **intended** regression the runs are FAIL against the old
baseline and are refused: delete the old baseline file, run the six invocations again, and accept those. The same applies
after a series has disappeared on purpose.

Run the tool for runs that become a baseline with commit information: `go run -buildvcs=true ./cmd/robotelos-load ...`
(what `judged-stack.ps1` prints), or build it with `go build ./cmd/robotelos-load`. A plain `go run` records no commit,
and such a record is refused.

Before writing, accepting also refuses baseline paths that differ only in case, from each other or from a file or directory
below `<stress-dir>/baselines`. Each baseline is written to a temporary file beside its target; they are renamed only when all
are written. When a rename fails after others succeeded, the error names which baselines were replaced and which were not.

Known gaps:

- The commit is that of the load generator only. The server's tree is not checked (`Target.Build` is `unknown`).
- Duplicate rows of one query and series in a hand-edited record are not refused.
- Several baseline files are not replaced atomically.

### Scenarios, bindings and what a result holds

| `--scenario` | Shape | Flags | What it shows |
|---|---|---|---|
| `fanout` | one conversation, N followers, one sender at a fixed rate | `--followers --events --warmup --interval` | The cost of one event per subscriber; delivery latency. |
| `many` | C conversations at once, each with its own sender and followers | `--conversations --followers --events --interval` | What the server pays for the number of conversations. |
| `idle` | N connections subscribed and silent for `--hold`, then one probe event | `--followers --hold` | Whether idle connections survive (a drop is an error), and the cost of idling in the server numbers. |
| `reconnect` | every follower drops at once and returns with its old view; `--during` events were sent while they were gone | `--followers --before --during` | The catch-up time, resumed or by snapshot; the check is on each follower's final view. |

`--transport` is `pipe` (in process, default), `ws`, `grpc` or `sse`. Without `--url` the tool starts a server on loopback for
the chosen binding. With `--url` it dials a deployed server and reads the bearer token from `ROBOTELOS_LOAD_TOKEN`, never from a
flag. A result also holds `server` (what the server counted over the whole run, in the names of the dashboard; only for a
server the tool started) and `process` (cpu time of the run, goroutines and heap at its end; for an external server this is
the generator's own cost). `--cpuprofile`, `--mutexprofile` and `--memprofile` write pprof files; with a server in the process they
cover generator and server together, so read the server's part with `go tool pprof -focus=protocol/server`.

One run of each on the Windows development machine, 100 followers and 300 events at 5 ms unless noted. **These are single
runs for checking that the tool works, not baselines**: the generator and the server share the process, Windows' clock steps
by about half a millisecond, and a run marked "not usable" had a generator that fell more than 1 ms behind its schedule.

| Run | p50 | p99 | Lost | Usable |
|---|---|---|---|---|
| fanout, pipe | 0.59 ms | 1.5 ms | 0 | yes |
| fanout, WebSocket | 0.73 ms | 3.7 ms | 0 | yes |
| fanout, gRPC | 0.88 ms | 4.2 ms | 0 | no |
| fanout, SSE | 0.77 ms | 3.9 ms | 0 | no |
| many, 50 conversations of 2 followers, 10 ms | 0.37 ms | 2.4 ms | 0 | yes |
| idle, 500 connections held 3 s, then one probe | 1.9 ms | 7.4 ms | 0 | yes |
| reconnect, 200 followers back with 50 missed events (catch-up time) | 47 ms | 60 ms | 0 | yes |

Baselines are recorded only from a dedicated Linux host (slice M5), and only for runs that are usable.

### Before and after a change

A claim that a change made delivery cheaper or faster is shown in this order. The first is the strongest, because a count
does not drift.

1. **A count gate first.** If the change should make the server do less work (fewer store reads, fewer statements), the
   test `TestDeliveryReadsStayWithinCeiling` shows it. Run it before the change and note the reads per event and
   subscription; after the change **lower the ceiling in the same commit**, so that the gain cannot be lost unnoticed.
2. **Then a time comparison with `robotelos-load`**, for what a count cannot say (contention, scheduling, the binding). Use the
   same scenario, flags and machine for both sides, and nothing else running. Six runs per side is the least that lets
   `benchstat` state an interval.

Before the change, from the repository root (`bench/` is ignored by git):

```bash
mkdir -p bench && for i in 1 2 3 4 5 6; do go run ./cmd/robotelos-load --followers 100 --events 300 --warmup 30 --interval 5ms --bench bench/before.txt > /dev/null; done
```

On Windows without a Unix shell:

```powershell
New-Item -ItemType Directory -Force bench | Out-Null; 1..6 | ForEach-Object { go run ./cmd/robotelos-load --followers 100 --events 300 --warmup 30 --interval 5ms --bench bench/before.txt | Out-Null }
```

Make the change, then run the same command with `bench/after.txt`, and compare:

```bash
go run golang.org/x/perf/cmd/benchstat@latest bench/before.txt bench/after.txt
```

Rules for reading it:

- **A difference counts only with a p-value below 0.05.** `~` means no difference that can be told from noise: report it as
  "no difference", not as a small gain.
- **Check that the runs were usable.** `robotelos-load` writes `"usable": false` and a warning when the generator fell more than
  5 ms behind its schedule; such a run measured the generator. Rerun with a lower rate or fewer followers, on both sides.
  At send intervals of 5 to 10 ms this is a weak check (see "Usability limit").
- **Run `before` and `after` one right after the other**, and change one thing between them. The runs of one side follow each
  other, so a drift of the machine (heat, another process, a growing database) lands on the side that ran second. If the
  two sides disagree with what the count gate says, suspect the drift first and swap the order of the two sides.
- **Keep the flags identical**, the seed included. Do not compare a `--followers 100` run with a `--followers 200` run.
- **A Windows run is indicative.** Record a number in this document only when it comes from the dedicated Linux host and
  its runs were usable.

### Recording the baseline on a Linux host (M5)

Everything the run needs is built; the run itself is for a dedicated Linux host with nothing else on it, a PostgreSQL
instance and a data plane server with the gateway role (`cmd/robotelos-data-plane`, `ROBOTELOS_DATAPLANE_ROLES=gateway`). Setting up the database roles and migrations is described in
`db/AGENTS.md` and `cmd/robotelos-migrate`; **this recipe starts from a working gateway, and the whole path was not run on a
Linux host when it was written.** What was tested is each piece: the suite against a server in the same process over all
three bindings, the metrics reader and the profile fetch against fake endpoints, and the diagnostics listener inside a gateway
on a real PostgreSQL.

Start the gateway with the exporter and, if profiles are wanted, the diagnostics listener:

```bash
ROBOTELOS_DATAPLANE_ROLES=gateway OTEL_METRICS_EXPORTER=prometheus ROBOTELOS_GATEWAY_DIAG_ADDR=127.0.0.1:6060 ./dataplane
```

The Prometheus exporter listens on `localhost:9464` unless `OTEL_EXPORTER_PROMETHEUS_HOST` and `_PORT` say otherwise (the
OpenTelemetry default; check it against the running gateway). Keep the diagnostics address on loopback and reach it through an
SSH tunnel when the generator runs on another machine: a profile holds memory and stacks. The gateway refuses a public address.

Put the token of the gateway in `ROBOTELOS_LOAD_TOKEN` from the environment of the shell, never on the command line. Then, on the
generator machine, one suite per binding:

```bash
go build -o robotelos-load ./cmd/robotelos-load
```

A token is not sent in plain text to another host (see "Records, targets and exit codes"), and the gRPC binding of the
generator is plaintext. So from another machine, forward the gateway's ports to the generator's loopback first (SSH tunnel, as
for the diagnostics listener), or use `wss` or `https` for `ws` and `sse`. Each suite also writes one run record per case and
exits with the code of its worst case; without a disposable target a run against `--url` is INCOMPLETE (3).

```bash
./robotelos-load --suite baseline --runs 6 --transport ws --url ws://127.0.0.1:8787/v1/ws --metrics-url http://127.0.0.1:9464/metrics --out bench/baseline-ws
```

```bash
./robotelos-load --suite baseline --runs 6 --transport grpc --url 127.0.0.1:8788 --metrics-url http://127.0.0.1:9464/metrics --out bench/baseline-grpc
```

Each suite runs the cases of `suiteCases("baseline")`: `fanout` with 1, 10, 100 and 1000 followers, `many` with 10 and 100
conversations, `idle` with 100 and 1000 connections held for 30 s, and `reconnect` with 100 and 1000 followers. The idle cases
alone hold 30 s per run, six minutes for both sizes. A suite writes:

| File | Content |
|---|---|
| `report.md` | One row per case: runs, usable runs, median p50, p99 and max over the usable runs, the fault counts and a status. |
| `all.txt` | One benchmark line per run, for `benchstat`. |
| `<run_id>/` | The run record of one case (see "Records, targets and exit codes"). |
| `runs/<case>.<n>.json` | The full result of each run, with the server's numbers (the change in the Prometheus metrics over the run) and the generator's own cost. |
| `environment.txt` | Machine, Go version, commit (with `-dirty` for a tree with uncommitted changes), transport, target. |

What counts and what does not:

- **Only the status `ok` gets a number in this document.** `inconclusive` means fewer than three usable runs, usually because
  the generator fell behind its schedule: lower the rate (`--interval` is fixed by the suite, so run that case alone with a
  longer interval) or give the generator its own machine. `FAILED` means an event was lost, repeated or reordered, or a
  connection failed; that is a finding, not a result to tune away.
- **Server numbers are in the exporter's names**, for example `robotelos_stream_frames_total`, and cover the whole run including
  set-up and drain. Divide by the events sent to get a cost per event. For PostgreSQL statements use the database's own counters
  (`pg_stat_statements`) over the same window.
- **A profile** of one case: run that scenario alone with `--pprof-url http://127.0.0.1:6060 --pprof-dir DIR --pprof-seconds N`,
  where N is about the length of the measured phase.

To compare two builds, run the suite for each on the same host, one after the other, and compare the two `all.txt` files:

```bash
go run golang.org/x/perf/cmd/benchstat@latest bench/before/all.txt bench/after/all.txt
```

Then add a section "Baseline on PostgreSQL, Linux host (date)" to this document with the table of `report.md` (the `ok` rows),
the contents of `environment.txt` and the PostgreSQL version and pool size, and lower the ceilings of the count gates that
the numbers justify.

## Delivery after the feed (F2, 2026-11-17)

The feed (`realtime-delivery-design.md`, section 10) reads a conversation once for all its followers in a process. Measured
before and after on the same machine (i5-13600K, Windows, Go 1.27.4), the "before" being the commit without the feed.

**What it saves: reads of the store.** These are counts, not times, and they do not vary.

| Followers | Store reads per event, memstore (`views/event`) | PostgreSQL statements per event | PostgreSQL transactions per event |
|---|---|---|---|
| 1 | 2 → 1 | 35.7 → 30.2 | 5.0 → 4.3 |
| 10 | 20 → 1 | 220.9 → 30.1 | 42.2 → 4.4 |
| 100 | 200 → 1 | 2 062 → 30.4 | 412 → 4.4 |

The memstore numbers are `benchstat` over 6 runs (`DeliveryReads`, p = 0.002). The PostgreSQL numbers are 3 runs of
`BenchmarkPostgresDelivery` against `postgres:17.6` in Docker, 100 events each; with 3 runs `benchstat` cannot state an
interval, but the counts are the same in every run. The remaining 30 statements and 4.3 transactions per event are the
commit itself and the wake-ups, not delivery; they do not grow with the followers. The gate `TestDeliveryReadsStayWithinCeiling`
now holds the cost per event, for all followers together, to 1.5 reads (it was 2.5 per follower, which is 25 for 10 followers
and 125 for 50).

**Time to the last delivery.** On PostgreSQL one event took 12 ms with 1 follower, 43 ms with 10 and 191 ms with 100 (2 runs);
after the feed it takes 9.7, 9.2 and 10.8 ms (single samples, 3 runs each: not a statistic, but a factor of 17 at 100 followers).
On the memstore, where a read is nearly free, the time per event falls by 9 %, 17 % and 21 % (1, 10, 100 followers, p = 0.002) and
allocations by 2 %, 11 % and 16 %.

**What it does not improve, and where it got worse.**

- The **p99 of the delivery time** on the memstore benchmark is *worse*: +14 % (1 follower), no difference (10), +63 % (100 followers: 5.4 to
  8.8 ms), and +32 % for the ephemeral frames at 100. The "before" figure was very noisy (±69 %), the "after" one is steady (±9 %), and
  the Windows clock steps by half a millisecond, so the tail is partly measurement. The cause is probably that one goroutine now
  hands each batch to 100 subscriptions in turn, where before 100 pumps woke at the same moment on 20 cores.
- With **`robotelos-load`**, real clients, 100 followers, 300 events at 5 ms, 8 runs of each build one after the other, the latency
  does not differ: p50 780 to 743 µs, p99 3.5 to 3.9 ms (both `~`, spread ±32 to 47 %), and the process uses the same cpu time
  (30 to 33 s in each run). Of the 8 runs, 6 of the old build and 3 of the new one were usable (the generator kept within 1 ms of its
  schedule); with so few runs that is not a finding, but it is not a gain either.
- So on the memstore the feed saves reads that cost nothing, and shows no gain in latency. Its value is on PostgreSQL, where a read is a
  transaction.

**A stall in the old code.** One of three runs of the old build with 100 followers on PostgreSQL ended with `delivery stalled at 557 of 600`.
That is the stall of a delivery that was suspected earlier and never reproduced. The new build did not stall in 3 runs. That is too few to say the
feed fixes it, and the cause of the stall was not found.

Not measured: 1 000 followers, more than one process, the effect on idle connections (that is D2 and F3, the next step), and
the latency of a follower in the middle of a burst that makes it fall back to pulling.

## Delivery after the notification changes (F3, measured as F4 on 2026-11-17)

Same benchmarks as the PostgreSQL baseline (`delivery_bench_integration_test.go`), same machine, `postgres:17.6-alpine`; delivery 3 runs of 100
events, idle 2 runs of 6 s. The "before" columns are the baseline and the F2 section above. The code now has the feed (F2), sharded commit
channels, one listening connection, the head in the notification, and a 30 s poll while the connection is up (F3).

| Measure | Baseline | After F2 | After F3 |
|---|---|---|---|
| Statements per event, 1 / 10 / 100 followers | 37 / 219 / 2 016 | 30.2 / 30.1 / 30.4 | 26.7 / 26.7 / 27.1 |
| Transactions per event | 5.2 / 41.7 / 401 | 4.3 / 4.4 / 4.4 | 3.5 / 3.5 / 3.6 |
| Time to the last delivery, 1 / 10 / 100 followers | 18 to 20 / 48 / 141 to 171 ms | 9.7 / 9.2 / 10.8 ms | 10.9 / 8.5 to 10.9 / 10.8 to 13.4 ms |
| Wake-ups of a second process that follows nothing, per event | 2.0 | not measured | 1.0 |
| Idle transactions per second, 10 / 100 / 1 000 followers | 4 to 5 / 50 / 213 to 281 | not measured | 0 / 0 / 0 in a 6 s window |

Reading:

- The count of statements per event no longer depends on the followers and fell by another 12 % (the commit's own work and the wake-ups: a woken
  waiter reads nothing when the notification carries the head).
- The time per event did not change from F2: 9 to 13 ms is the commit and its round trips; the two runs differ by more than the change
  (the F2 figures were single samples).
- **The second process is still woken once per event.** That is the turn channel (`robotelos`): a message queues an agent turn, and every
  process that runs workers listens to it, so each of them is woken. The wake-ups for the conversation itself are gone (the other one of
  the two). Taking the turn wake-up away needs the workers to be told by claiming interest in agent ids, which is not designed.
- **Idle:** the 6 s window cannot show a poll that happens every 30 s, so "0" means no poll in the window. The rate that follows from the
  design is one head read per followed conversation every 30 s, and all followers of one conversation share it. The old figure was one read
  per follower every 2 s. For 1 000 conversations with one follower each the rate is about 33 transactions per second (computed, as written in
  `realtime-delivery-design.md`, 10.8); that case, many conversations, is not a benchmark yet.

Not measured: 1 000 followers on several processes, a mix of slow and fast followers, the many-conversations idle case above, and the run on a
dedicated Linux host (M5).

## Fuzzing

Fuzz targets are not benchmarks, but they run from the same `make` file and share its rules. Every `Fuzz` function of every
root Go module is one entry of `FUZZ_TARGETS` in the `Makefile`, and `TestEveryFuzzTargetIsInAMakeTarget` fails when
one is missing or stale.

```bash
make test-fuzz-short                           # every target, FUZZTIME each (default 10s, about 10 minutes)
make test-fuzz-long                            # every target, FUZZTIME_LONG each (default 5m, about 3 hours)
make test-fuzz-short FUZZ_SKIP_TAGS=integration  # without a container engine: skips the target that starts PostgreSQL
```

A normal `go test` replays the committed inputs under `<pkg>/testdata/fuzz/<Name>/` (at most 50 per target, the smallest of a
short run). A failing run leaves its input in the same directory: commit it together with the fix. The recipes are POSIX sh;
on Windows `make` needs Git Bash's `sh` on `PATH`.
