---
title: "Read the results"
description: "Read a verdict, an exit code and a run record, follow the Explore and trace links of a finding, and decide whether a failure is a regression or noise."
weight: 5
---

A run with `--out` ends with a verdict, an exit code and a directory of files. This page tells you what each of them means and what to do when the verdict is not PASS.

## Before you start

- You ran a load test with `--out`, as in the [quick start](/docs/operate/load-kit/quick-start/).
- For queries and findings you ran a [judged run](/docs/operate/load-kit/judged-runs/).

## Verdicts and exit codes

| Verdict | Exit | Meaning |
|---|---|---|
| PASS | 0 | Everything that was checked is within its limit. |
| FAIL | 1 | An event was lost, repeated or reordered, an error was counted, `--slo-p99` was missed, or a query is above its limit. |
| (bad arguments) | 2 | The command was refused before it ran. No record. |
| INCOMPLETE | 3 | The run cannot say. The generator was not usable, the cleanup is unknown, a query could not be judged, or nothing was measured. |
| TECHNICAL_ERROR | 4 | The run could not be carried out: an error, or a Grafana or Prometheus query that could not be asked. |
| cancelled | 5 | You stopped it (Ctrl-C). A cancelled run says so whatever its verdict would be. |

When several things are true, a FAIL wins over a technical error, and a technical error wins over INCOMPLETE. A suite returns the exit code of its worst case, in the order cancelled, FAIL, technical error, INCOMPLETE, PASS.

`go run` turns every non-zero code into 1 and prints `exit status N`. Build the binary to see the real code (see the quick start).

Without `--out` there is no record and only the codes 0, 1 and 2 exist. See [Quick start](/docs/operate/load-kit/quick-start/#check-the-exit-code).

## What the terminal shows

All of this goes to stderr. Stdout holds the JSON result of a single run.

```text
fanout-followers-2 run 1/6: usable=true
...
run record PASS: /path/to/stress-runs/20260101T120000Z-abc12345-smoke-fanout-followers-2-1a2b3c4d
```

- `<case> run n/N: usable=...` after each run of a suite case.
- `FAIL: lost 1, duplicates 0, reordered 0, errors 0` or `FAIL: p99 ... exceeds the objective ...` for a single run.
- `WARNING: the generator fell ... behind its schedule; do not compare this run`.
- `<case>: a timing is above its limit, repetition 1/2` while a slow timing is confirmed.
- `run record <VERDICT>: <directory> <reasons>`, one line per record. The reasons are separated by `; `.
- For each finding with links: `finding query NAME{series}: reason`, then `  explore: URL` and `  traces: URL`.
- `suite ended early: ...` when a case could not be carried out. The report written so far says how far it got.

## The files

For a single run, `--out DIR` gives `DIR/<run_id>/`. For a suite, `DIR` also holds the suite's own files.

| File | Content |
|---|---|
| `<run_id>/run.json` | The record, schema `robotelos.stressrun/1`: verdict, reasons, warnings, metrics, queries, git, environment, target, artifacts with SHA-256. Fields are in the [reference](/docs/operate/load-kit/reference/#the-run-record). |
| `<run_id>/report.md` | The same for a person. |
| `<run_id>/all.txt` | One benchmark line per run, for `benchstat`. |
| `<run_id>/runs/<n>.json` | The full result of each run. |
| `<run_id>/runs/repeat<k>.<n>.json` | The runs made to confirm a slow timing. They are in no `all.txt`. |
| `DIR/report.md` (suite) | One row per case: runs, usable runs, medians of p50, p99 and max over the usable runs, fault counts and a status (`ok`, `inconclusive` or `FAILED`). |
| `DIR/all.txt`, `DIR/runs/<case>.<n>.json`, `DIR/environment.txt` (suite) | The benchmark lines, the full results, and machine, Go version, commit, transport and target. |

The `<run_id>` is the UTC start time, the first 8 characters of the commit (or `unknown`), the suite and the case, and 8 random hexadecimal characters. The files are written with mode 0600. Any declared token is removed from every file, and a file whose name holds one is deleted.

`report.md` starts with a table of the run (commit, environment, target, seed, generator, cleanup) and then has these sections when they have something to say: Reasons, Warnings, Findings, Metrics, Oracle, Faults, Series, Fuzz, Leftovers and Artifacts. Read Reasons first. It says why the verdict is not PASS.

A suite case is `ok` only with at least 3 usable runs. `inconclusive` means fewer, usually because the generator fell behind its schedule. `FAILED` means an event was lost, repeated or reordered, or a connection failed. That is a finding, not a number to tune away.

## Query statuses

Each query of a judged run gives one result per label set:

| Status | Meaning |
|---|---|
| PASS | The value is at or below its limit. |
| FAIL | The value is above its limit. The reason starts with `regression:` and shows the run value and the baseline median, minimum, maximum and runs. |
| NOT_APPLICABLE | The query does not apply to this suite or scenario. It does not change the verdict. |
| NOT_JUDGED | There was nothing to compare with, or no answer: no baseline, a baseline of fewer than 6 runs, another load, a changed query, no data, or the query could not be asked. The record is INCOMPLETE. If the backend could not be reached or the query failed, it is TECHNICAL_ERROR. |

## Explore and trace links

A finding is a query result that is FAIL or NOT_JUDGED. Each gets links into the Grafana the run was judged with, over the window of the run. The load tool sends the run id of every case as a baggage member, and the server puts it on its request spans as `robotelos.load.run.id`:

- `explore` opens the query exactly as it was asked, at the same time, so the instant value shown is the judged one.
- `run_traces` ("Traces, this run") is a Tempo search for the request spans that carry the run id, and below them the spans of the series: `{ span.robotelos.load.run.id = "<id>" } >> { name = "robotelos.store.<op>" && duration > <limit> }`. It needs a valid run id and exactly one Tempo data source.
- `traces` ("Traces, time window") is the Tempo search for the spans of the series over the window, for a query that declares a `trace` in `queries.json`, without the run id. It lists the slow spans of every run in that window. For a timing with a baseline both searches only find spans slower than the limit.

Limits. The store spans of a turn are in a trace of their own, linked to the request span, so the run-id search does not find them (issue 126). The judge's own warm-up, before the measured window, is not tagged. The warm-up events a scenario sends itself are tagged with the id of the case. The link text is tested; the search result is not verified, because it is not known whether Tempo accepts the `>>` operator with an unquoted dotted attribute name.

They are in `run.json` (`links.explore`, `links.run_traces`, `links.traces` on the query result), in the Findings of `report.md` and on stderr. PASS and NOT_APPLICABLE results have none. Links change no verdict and no exit code, and a baseline never holds them.

You may not get a link. Explore needs exactly one Prometheus data source in the Grafana. Traces need exactly one Tempo data source, otherwise the record has a warning (`no trace links: Grafana has N Tempo datasources, exactly 1 is needed`). A series with a label that is not a plain name, or a query that excepts the label value, has no trace link.

## When the verdict is not PASS

### FAIL

1. Read the Reasons. Do not skip to the numbers.
2. If an event was lost, repeated or reordered, or a connection failed, treat it as a defect. Rerun once to see if it repeats, then look at the code path. Do not change the rate to make it go away.
3. If a query is FAIL, open its Explore link and look at the window. For a store operation, open the trace link.
4. Check that the generator was usable (below), then rerun the case with nothing else running on the machine.
5. If the regression is intended, replace the baseline as described in [Judged runs and baselines](/docs/operate/load-kit/judged-runs/#accept-a-baseline).

### INCOMPLETE

Read the reasons. The usual ones:

| Reason | What to do |
|---|---|
| `the generator was not usable` | Lower the rate (a longer `--interval`) or the number of followers, close other programs, or give the generator its own machine. |
| `the cleanup was not done` | The target is not marked `disposable`. Mark a throwaway target in the target file. Never mark a shared one. |
| a query `no baseline ...` or `not compared ...` | Accept a baseline for this environment, suite, case and load. |
| `above the limit once, not confirmed` | A repetition could not be made, so the run is INCOMPLETE. Rerun when the target is quiet. The same text also appears on a query that passed: the value was above the limit once, but the repetitions were not. That is a PASS and needs no action. |
| `nothing was measured or judged` | The run did no work. Check the target and the flags. |

### TECHNICAL_ERROR

Read the `error` field of `run.json` or the reason in the record. Typical causes: the token is wrong, the server is down, the Grafana address cannot be reached, or the Grafana holds more than one Prometheus data source. A technical error is not a finding about the server.

## Noise or regression

- **Usable generator.** `usable` is `true` only when `max_schedule_lag_ns` is at most 5 ms and nothing was lost, repeated, reordered or failed. At send intervals of 5 to 10 ms, 5 ms is half an interval or more, so "usable" is a weak claim there.
- **Rerun.** Repeat a suspicious run on the same machine, with the same flags, right after the first. A real regression repeats.
- **Confirmation.** A judged timing above its limit is rerun twice automatically and fails only when the median of three is above the limit. A count is never confirmed.
- **Counts before times.** A count of store operations or journal events does not drift with the machine. A count FAIL is stronger evidence than a timing FAIL.
- **Compare with `benchstat`.** With `--bench`, run each side at least six times and compare. A difference counts only with a p-value below 0.05.
- **One machine.** A developer machine runs the generator, the server and your editor together. Treat a single number as indicative. In an earlier series of judged runs on unchanged code, some timing FAILs were not explained.

## Next steps

- [Agents and CI](/docs/operate/load-kit/agents-and-ci/)
- [Reference](/docs/operate/load-kit/reference/)
