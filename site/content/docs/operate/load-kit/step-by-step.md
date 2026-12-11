---
title: "Step by step: from clone to a judged verdict"
linkTitle: "Step by step"
description: "Follow one path from a clone of the repository to a judged load-test verdict: build the tool, run scenarios and a suite, start the local stack, record a baseline and judge a run."
weight: 1
---

This page is one linear path. You start with a clone and end with a verdict from a judged run against a baseline you recorded yourself. Each step gives the command, the output to expect and a check before you go on. The other pages of the [Load Kit](/docs/operate/load-kit/) explain the parts. This page strings them together.

Steps 1 to 6 need only the Go toolchain and take a few minutes. Steps 7 to 10 need Docker and PowerShell 7 and take about an hour, most of it waiting.

{{% alert title="Steps 7 to 10 were not run" color="warning" %}}
Steps 1 to 6 were run while this page was written, and their output shapes come from real output. The numbers are rounded or invented. Steps 7 to 10 were written from `scripts/judged-stack.ps1` and from the code of `robotelos-load`. Docker was not started, so the stack, the baseline and the judged run were not run for this page. Expect small differences, and report them.
{{% /alert %}}

Commands show a POSIX shell. Where PowerShell differs, it is shown after it. Run everything from the repository root.

## Step 1: Clone the repository and check Go

```bash
git clone https://github.com/robotelos/robotelos.git
cd robotelos
go version
git status --short
```

`go.mod` names the version: `go 1.27.0` with `toolchain go1.27.5`. A newer `go` command downloads the toolchain it needs. Expected output:

```text
go version go1.27.5 linux/amd64
```

`git status --short` prints nothing.

The tree must be clean now, before the build in step 2. The tool does not look at your working tree when it runs. It reads a build stamp, written into the binary when you build it, that says whether the tree had uncommitted changes at that moment. A binary built from a dirty tree marks every run it makes as dirty, and a dirty run can never become a baseline.

**Check before you go on:** `go version` shows go1.27 or newer, and `git status --short` prints nothing.

## Step 2: Build the binary

```bash
go build -buildvcs=true -o bin/robotelos-load ./cmd/robotelos-load
```

```powershell
go build -buildvcs=true -o bin\robotelos-load.exe .\protocol\cmd\robotelos-load
```

Git ignores `bin/`, so the output does not dirty the tree. Build instead of using `go run` for two reasons:

- `go run` turns every non-zero exit code of the program into 1 and prints `exit status N`. The exit codes 2 to 5 mean different things, and you see them only with a built binary.
- The build stamp holds the commit. A run from `go run` has no commit, and a run without a commit is refused as a baseline.

The command prints nothing. Confirm that the stamp holds the commit and no `-dirty`:

```bash
./bin/robotelos-load --scenario fanout --followers 1 --events 5 --warmup 1 | grep '"commit"'
```

```text
    "commit": "0123456789abcdef0123456789abcdef01234567"
```

In PowerShell, run `.\bin\robotelos-load.exe ... | Select-String '"commit"'`. The rest of this page writes `./bin/robotelos-load` and uses `.\bin\robotelos-load.exe` in PowerShell. The `$?` of a shell becomes `$LASTEXITCODE`.

**Check before you go on:** the commit is 40 hexadecimal characters and does not end in `-dirty`.

## Step 3: A first smoke run

```bash
./bin/robotelos-load --scenario fanout --followers 3 --events 20 --warmup 5
echo $?
```

The tool starts a server inside its own process, on an in-memory pipe, so it needs no token or database. It subscribes 3 followers to one conversation, sends 5 warm-up events and 20 measured events 10 ms apart, and prints one JSON document on stdout. The fields that matter:

```json
{
  "scenario": "fanout",
  "usable": true,
  "steady": {
    "events": 20,
    "deliveries": 60,
    "lost": 0,
    "duplicates": 0,
    "reordered": 0,
    "errors": 0,
    "max_schedule_lag_ns": 700000,
    "percentiles": { "p50": 420000, "p99": 1300000 }
  }
}
```

The real document has more fields: `params`, `env`, `server` and `process`. They are explained in the [quick start](/docs/operate/load-kit/quick-start/#read-the-result).

- `deliveries` is `events` times `followers`: every follower saw every event.
- `lost`, `duplicates`, `reordered` and `errors` must all be 0.
- `percentiles` is the delivery latency in nanoseconds, measured from the intended send time.
- `usable` is `true` when the generator stayed within 5 ms of its schedule and nothing went wrong. Compare only usable runs.

The last output line is the exit code:

```text
0
```

**Check before you go on:** `usable` is `true`, the four counts are 0 and the exit code is 0.

## Step 4: Keep the run as a record

Add `--out`. Write into `stress-runs`, which git ignores. Never write output into the repository root or into another directory that git does not ignore: an untracked file there would make the tree dirty.

```bash
./bin/robotelos-load --scenario fanout --followers 3 --events 20 --warmup 5 --out stress-runs/first > /dev/null
echo $?
```

```powershell
.\bin\robotelos-load.exe --scenario fanout --followers 3 --events 20 --warmup 5 --out stress-runs\first > $null
$LASTEXITCODE
```

Stderr names the record, and the exit code is now that of the record:

```text
run record PASS: /path/to/stress-runs/first/20260101T120000Z-01234567-fanout-1a2b3c4d
0
```

The record is a directory:

```text
stress-runs/first/20260101T120000Z-01234567-fanout-1a2b3c4d/
  run.json     verdict, reasons, metrics, git, environment, target
  report.md    the same for a person
  all.txt      one benchmark line per run, for benchstat
  runs/1.json  the full result of the run
```

Open `report.md`. It starts with a table that shows the commit, the environment, the target (`in-process` here), the generator (`usable`) and the cleanup (`done`), then the metrics. A commit without `(dirty)` confirms step 1.

**Check before you go on:** the first line of `report.md` says `PASS` and the Commit row has no `(dirty)`.

## Step 5: Run the four scenarios

Each scenario is a different shape of load. With `--transport ws` and no `--url`, the tool starts a WebSocket server on `127.0.0.1` in its own process. That needs no token.

```bash
./bin/robotelos-load --transport ws --scenario fanout --followers 3 --events 20 --warmup 5
./bin/robotelos-load --transport ws --scenario many --conversations 2 --followers 2 --events 20
./bin/robotelos-load --transport ws --scenario idle --followers 3 --hold 1s
./bin/robotelos-load --transport ws --scenario reconnect --followers 2
```

Each prints a JSON document like the one in step 3. The `scenario` field says `fanout`, `many-conversations`, `idle` and `reconnect-storm`. For `idle` the document reports one probe event, and for `reconnect` the catch-up of the followers after they came back.

**Check before you go on:** each run has `usable: true`, `lost`, `duplicates`, `reordered` and `errors` at 0 and exit code 0. [Scenarios and transports](/docs/operate/load-kit/scenarios/) explains the flags of each scenario.

## Step 6: Run the smoke suite

A suite runs a fixed list of cases, six runs each, and writes everything to `--out`.

```bash
./bin/robotelos-load --suite smoke --out stress-runs/smoke > /dev/null
echo $?
```

It takes about ten seconds. Stderr shows one line per run, then one record line per case:

```text
fanout-followers-2 run 1/6: usable=true
...
reconnect-followers-2 run 6/6: usable=true
run record PASS: /path/to/stress-runs/smoke/20260101T120000Z-01234567-smoke-fanout-followers-2-1a2b3c4d
run record PASS: /path/to/stress-runs/smoke/20260101T120006Z-01234567-smoke-many-conversations-2-2b3c4d5e
run record PASS: /path/to/stress-runs/smoke/20260101T120010Z-01234567-smoke-idle-connections-3-3c4d5e6f
run record PASS: /path/to/stress-runs/smoke/20260101T120010Z-01234567-smoke-reconnect-followers-2-4d5e6f70
```

Four records, one per case. Open `stress-runs/smoke/report.md`:

```text
| Case | Runs | Usable | p50 | p99 | max | Lost | Duplicates | Reordered | Errors | Status |
| fanout-followers-2 | 6 | 6 | 450µs | 700µs | 700µs | 0 | 0 | 0 | 0 | ok |
...
```

A case is `ok` with at least 3 usable runs. The suite exit code is that of its worst case.

**Check before you go on:** four `run record PASS` lines, every status `ok` and exit code 0. This is the shape of the runs you judge in step 8.

## Step 7: Start the local judged stack

From here on, Docker and PowerShell 7 are needed. Open a terminal and run:

```powershell
pwsh scripts/judged-stack.ps1
```

The script stays in the foreground. Leave this terminal open and use a second terminal for steps 8 and 9. It starts PostgreSQL and a Grafana with Prometheus and Tempo in containers, migrates the database, builds and runs the gateway with a mock agent, and writes a generated token and a target file into a temporary directory outside the repository. It never prints the token. Ports are in [Judged runs and baselines](/docs/operate/load-kit/judged-runs/#start-the-local-stack).

When the stack is ready, the script prints the command for the second terminal:

```text
When the gateway has started, in another window from the repository root:
  go run -buildvcs=true ./cmd/robotelos-load --judge --targets '<temp>/robotelos-judged/targets.yaml' --target judged-local --transport ws --suite smoke --out stress-runs
```

Copy the path of the target file from your own output. It names a target `judged-local` with the gateway address, the token file, the Grafana address of the stack and the environment `local`. The target is marked `disposable`, so a run is allowed to leave data in it. Use the binary from step 2 instead of `go run`, as the next steps do.

**Check before you go on:** the script printed the `--judge` command, and the Grafana of the stack answers at `http://127.0.0.1:3330`.

## Step 8: Record the baseline

A judged run compares the server's own metrics with a baseline. Before a baseline exists, every judged run is INCOMPLETE (exit 3), so you record one first. A baseline needs at least 6 runs of each case, and each run is a separate `--judge` invocation of the suite. A suite's `--runs 6` gives one record per case, not six.

{{% alert title="This takes time" color="info" %}}
Each case of a judged run takes at least 105 s: 30 s quiet, a window of at least 60 s, 15 s quiet. The smoke suite has 4 cases, so one invocation takes about 7 minutes or more. Six invocations take 42 minutes or more. Do not shorten the pauses: the queries need the exports of the server in the window.
{{% /alert %}}

The `--judge` command needs everything it is refused without: the server address (`--url`, or a target that has one), `--out`, a Grafana address (`--grafana-url`, or the target's) and an environment (`--environment`, or the target's). Naming the generated target gives it all of them. In the second terminal, replace the placeholder with the path your script printed:

```bash
for i in 1 2 3 4 5 6; do
  ./bin/robotelos-load --judge --targets /path/to/targets.yaml --target judged-local \
    --transport ws --suite smoke --out stress-runs/judged/r$i
  code=$?
  if [ "$code" -ne 3 ]; then echo "run $i ended with exit code $code" >&2; break; fi
done
```

```powershell
foreach ($i in 1..6) {
  .\bin\robotelos-load.exe --judge --targets C:\path\to\targets.yaml --target judged-local `
    --transport ws --suite smoke --out stress-runs\judged\r$i
  if ($LASTEXITCODE -ne 3) { throw "run $i ended with exit code $LASTEXITCODE" }
}
```

The loop must not stop on exit code 3, the code for INCOMPLETE. Expect exit 3 at every invocation, and in the report a reason like `no baseline for environment local`. Any other code is a real problem: stop and read [Read the results](/docs/operate/load-kit/reading-results/).

If you want to name the pieces yourself instead of a target file, the same command reads:

```bash
./bin/robotelos-load --judge --url ws://127.0.0.1:8797/v1/ws --grafana-url http://127.0.0.1:3330 \
  --environment local --transport ws --suite smoke --out stress-runs/judged/r1
```

That form needs the token in `ROBOTELOS_LOAD_TOKEN`, and without a target file the target is not marked `disposable`. Prefer the target file.

The six output directories go below `stress-runs/judged/`. Keep them apart from the runs of steps 4 and 6: accepting reads every `run.json` below the directories you give it, and the unjudged records of those steps have no queries and would refuse the whole set.

Now accept the baseline. Every flag goes before the first directory:

```bash
./bin/robotelos-load --accept-baseline stress-runs/judged/r1 stress-runs/judged/r2 stress-runs/judged/r3 stress-runs/judged/r4 stress-runs/judged/r5 stress-runs/judged/r6
```

```powershell
.\bin\robotelos-load.exe --accept-baseline (1..6 | ForEach-Object { "stress-runs\judged\r$_" })
```

The command asks no server. It prints one line per file:

```text
baseline written: stress/baselines/local/smoke/fanout-followers-2.json
baseline written: stress/baselines/local/smoke/many-conversations-2.json
baseline written: stress/baselines/local/smoke/idle-connections-3.json
baseline written: stress/baselines/local/smoke/reconnect-followers-2.json
```

The files land in `stress/baselines/<environment>/<suite>/<case>.json`; these runs use the `mock` agent. A baseline of another agent lands in its own directory, `stress/baselines/<environment>/<suite>/<agent>/<case>.json`. Pass `--stress-dir DIR` to use another directory. For each query and series a file holds the median, minimum and maximum over the six runs. Git does not ignore `stress/baselines/`: the files are untracked, and they make the tree dirty (see step 9). If anything is refused, nothing is written, and each refusal names the record. [Judged runs and baselines](/docs/operate/load-kit/judged-runs/#accept-a-baseline) lists the common causes, among them a dirty build, a missing commit, and fewer than 6 records of a case.

**Check before you go on:** four `baseline written:` lines, exit code 0.

## Step 9: Judge a run against the baseline

Run the same command once, with the same suite, transport and environment, and its own output directory:

```bash
./bin/robotelos-load --judge --targets /path/to/targets.yaml --target judged-local \
  --transport ws --suite smoke --out stress-runs/judged/verdict
echo $?
```

```powershell
.\bin\robotelos-load.exe --judge --targets C:\path\to\targets.yaml --target judged-local `
  --transport ws --suite smoke --out stress-runs\judged\verdict
$LASTEXITCODE
```

{{% alert title="Reuse the binary of step 2" color="warning" %}}
Run the binary you built in step 2. Before that build, only ignored paths (`bin/`, `stress-runs/`) had changed, so it was stamped clean, and it stays clean after the baseline files exist. The accepted baseline files are untracked. If you rebuild now, or use `go run -buildvcs=true`, the new binary is stamped dirty, every record says `(dirty)`, and none of its runs can become a baseline. To rebuild, commit the baseline files first.
{{% /alert %}}

The run takes 7 minutes or more. Stderr ends with one line per case:

```text
run record PASS: /path/to/stress-runs/judged/verdict/20260101T130000Z-01234567-smoke-fanout-followers-2-1a2b3c4d
run record PASS: ...
```

Read the verdict and the exit code:

| Verdict | Exit | What it says |
|---|---|---|
| PASS | 0 | Every query is within its limit. |
| FAIL | 1 | A query is above its limit, or an event was lost, repeated or reordered. |
| INCOMPLETE | 3 | A query could not be judged. |

A timing that is above its limit is run twice more before it counts. Open `report.md` of a case and read Reasons first. A finding is a query result that is FAIL or NOT_JUDGED. Stderr prints it with its links:

```text
finding query store-operation-p99{operation="update"}: regression: 0.31 s above the limit 0.20 s (baseline median 0.12 s, min 0.11 s, max 0.16 s, 6 runs)
  explore: http://127.0.0.1:3330/explore?...
  traces: http://127.0.0.1:3330/explore?...
```

The limit of a timing is the baseline maximum times 1.25. A count may not rise above the baseline maximum plus the spread between its maximum and minimum. Open the `explore` link to see the query over the window of the run, and the `traces` link to find the slow spans. If an invented regression is what you want to see, start the stack with `-StoreDelay` as described in [Judged runs and baselines](/docs/operate/load-kit/judged-runs/#slow-a-store-operation-on-purpose).

**Check before you go on:** you know the verdict and the exit code, and a FAIL has a reason you read.

## Step 10: Stop the stack and clean up

Press Ctrl-C in the first terminal to end the gateway, then run:

```powershell
pwsh scripts/judged-stack.ps1 -Stop
```

This removes the containers, their data, the gateway process and the generated files, token included. Then remove the run outputs:

```bash
rm -rf stress-runs
```

```powershell
Remove-Item -Recurse -Force stress-runs
```

The baseline files in `stress/baselines/` stay. Review them and commit them like code, or delete them if the numbers came from a machine you do not trust. A baseline from a developer machine is indicative only.

**Check before you go on:** `docker ps` shows no `robotelos-judged` container, and `git status --short` shows only the files you meant to keep.

## When something fails

| What you see | What to do |
|---|---|
| `go run` prints `exit status 1` | Build the binary (step 2) and read the real exit code. |
| `usable: false` and a `WARNING` line | The generator fell behind its schedule. Use a longer `--interval` or fewer followers, close other programs, and run again. |
| `lost`, `duplicates` or `reordered` above 0, verdict FAIL | A defect in the delivery path. Run once more to see if it repeats, then look at the code. Do not change the rate to hide it. |
| Exit 2 with a `--url` and a message that names `ROBOTELOS_LOAD_TOKEN` | Set `ROBOTELOS_LOAD_TOKEN`, or use the target file of the stack. A `ws` run with no `--url` needs none. |
| INCOMPLETE, exit 3, `no baseline for environment ...` | Expected before step 8. Record a baseline for this environment, suite and case. |
| INCOMPLETE, `the cleanup was not done` | The target is not marked `disposable`. Use the target file of the stack. |
| INCOMPLETE, `not compared: the load of the run differs ...` | Use the same suite, transport and runs as the baseline. |
| `no baseline was accepted` and a record named | Read the named refusal. Typical: fewer than 6 records of a case, or a dirty build. |
| A record says `(dirty)` | The binary was built from a tree with changes. Commit or remove them, rebuild, and rerun. |
| FAIL on a query | Open the Explore link, rerun once on a quiet machine. A single FAIL on a developer machine is a reason to repeat, not a finding. |
| TECHNICAL_ERROR, exit 4 | The token, the address or the Grafana is wrong, or the stack is down. Read the `error` field of `run.json`. |
| Exit 5 | You stopped the run with Ctrl-C. |

The full list, with the reasons and the order in which verdicts win, is in [Read the results](/docs/operate/load-kit/reading-results/).

## Next steps

- [Read the results](/docs/operate/load-kit/reading-results/)
- [Judged runs and baselines](/docs/operate/load-kit/judged-runs/)
- [Agents and CI](/docs/operate/load-kit/agents-and-ci/)
