# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

"""The result file of one proof of the IMS lab. "robotelos-e2e telephony --profile ims-ordinary-calls" grades it.

Every value in it is a constant of this module, a commit or a digest. So no number, address, Call-ID or message gets in.
"""

from contextlib import contextmanager
from enum import Enum
import json
import os
from pathlib import Path
import re


FILE_NAME = "telephony-run.json"
# The image of the runner holds what it was built from here.
LAB = Path("/opt/ims-lab")
COMMIT = re.compile(r"[0-9a-f]{40}")
DIGEST = re.compile(r"sha256:[0-9a-f]{64}")

# A copy of the catalog, ims/compat/catalog/catalog.json. Its test compares the two through the fixture file.
CATALOG = 1
CASES = (
    "call-busy-originating",
    "call-busy-terminating",
    "call-busy-no-rule",
    "call-as-stopped-originating",
    "call-as-refusing-originating",
    "call-answered-originating-caller-hangs-up",
    "call-answered-originating-callee-hangs-up",
    "call-answered-terminating-caller-hangs-up",
    "call-answered-terminating-callee-hangs-up",
    "call-answered-both-subscribers-caller-hangs-up",
    "call-cancelled-while-ringing",
    "call-callee-answers-503",
    "call-as-refusing-terminating",
    "call-as-stopped-terminating",
    "call-as-paused-originating",
    "call-as-paused-terminating",
    "call-as-restarted-while-ringing",
    "call-next-service-originating",
    "call-next-service-terminating",
    "call-next-service-only",
)
# Nobody has decided yet what must happen in them.
OPEN_CASES = ("call-callee-answers-503", "call-as-restarted-while-ringing")


class Observation(Enum):
    """What was seen instead of the right behavior."""
    PHONE_NOT_REACHED = "phone-not-reached"
    PHONE_RANG_AGAIN = "phone-rang-again"
    PHONE_RINGS_ON = "phone-rings-on"
    PHONE_NOT_READY = "phone-not-ready"
    CALL_NOT_COMPLETED = "call-not-completed"
    WRONG_PATH = "wrong-path"
    WRONG_COUNTERS = "wrong-counters"
    NEXT_SERVICE_NOT_REACHED = "next-service-not-reached"
    SERVER_NOT_ASKED = "server-not-asked"
    SERVER_FAILED = "server-failed"
    PROOF_MISSING = "proof-missing"
    CONTROL_FAILED = "control-failed"
    UNEXPECTED_ERROR = "unexpected-error"


class LabError(RuntimeError):
    """An error with the observation for the result file. Its message is only for the output of the proof."""

    def __init__(self, observation, message):
        super().__init__(message)
        self.observation = Observation(observation)


def failure(observation):
    return {"outcome": "fail", "observation": observation.value}


def success(case):
    if case in OPEN_CASES:
        return {"outcome": "open", "reason": "recorded and not judged yet"}
    return {"outcome": "pass"}


def new_run(commit, program, core_commit, lab_sources, cases):
    return {
        "version": 2,
        "catalog": CATALOG,
        "environment": "ims-lab",
        "run": {"commit": commit, "program_sha256": program, "driver": "ims-lab-isc", "fixture": "ims-lab-sipp-scenarios"},
        "ims_run": {"core": "kamailio", "core_commit": core_commit, "lab_sources_sha256": lab_sources},
        "cases": cases,
    }


def check(run):
    """Refuses a run with any other value. The error does not repeat the value."""
    commits = run["run"]["commit"], run["ims_run"]["core_commit"]
    digests = run["run"]["program_sha256"], run["ims_run"]["lab_sources_sha256"]
    if not (all(map(COMMIT.fullmatch, commits)) and all(map(DIGEST.fullmatch, digests))):
        raise RuntimeError("the result file needs full commits and SHA-256 digests")
    if run != new_run(commits[0], digests[0], commits[1], digests[1], run["cases"]):
        raise RuntimeError("the result file would hold a value that is not in the lists of the lab")
    for case, result in run["cases"].items():
        if case not in CASES or result not in (success(case), *map(failure, Observation)):
            raise RuntimeError("the result file would hold a case or a result that is not in the lists of the lab")


class Result:
    """Collects the outcomes of one proof and writes the file after each of them. Without a file it only collects.

    The proof stops at its first failure.
    """

    def __init__(self, file, run):
        self.file = file
        self.run = run
        self.seen = set()
        self.waiting = []  # for each block around the current case, its cases that are not recorded yet
        self.stopped = False
        self.write({})

    def describe(self):
        if self.file is None:
            return ("No result file: the lab does not know the commit of the working tree, so this run cannot be graded. "
                    "Before 'up', run: export ROBOTELOS_COMMIT=$(git rev-parse HEAD). In a lab that runs already, add it to "
                    "the proof: docker compose exec -e ROBOTELOS_COMMIT=$(git rev-parse HEAD) runner ims-lab-test isc")
        return f"Result file of this run: {self.file}"

    @contextmanager
    def case(self, case):
        """Runs one case. Its pass waits for the end of the blocks around it, a failure is written at once."""
        if case not in CASES or case in self.seen:
            raise RuntimeError("the proof runs a case that is not in its list, or runs it again")
        self.seen.add(case)
        try:
            yield
        except Exception as error:
            self.stopped = True
            self.record(case, failure(error.observation if isinstance(error, LabError) else Observation.UNEXPECTED_ERROR))
            raise
        if self.waiting:
            self.waiting[-1].append(case)
        else:
            self.record(case, success(case))

    @contextmanager
    def block(self):
        """Holds its cases back until it ends, because a control or the stop of the server can still take them back.

        When a case fails, the others of the block stay missing: nobody has run their control.
        """
        cases = []
        self.waiting.append(cases)
        try:
            yield
        except Exception:
            if not self.stopped:
                self.stopped = True
                for case in cases:
                    self.record(case, failure(Observation.CONTROL_FAILED))
            raise
        finally:
            self.waiting.pop()
        for case in cases:
            self.record(case, success(case))

    def record(self, case, result):
        if self.file is not None:
            self.write(self.run["cases"] | {case: result})

    def write(self, cases):
        if self.file is None:
            return
        run = self.run | {"cases": {case: cases[case] for case in CASES if case in cases}}
        check(run)
        new = self.file.with_name(f"{self.file.name}.new")
        new.write_text(json.dumps(run, indent=2) + "\n", encoding="ascii")
        os.replace(new, self.file)
        self.run = run


def start(directory, commit, program_sha256, lab=LAB):
    """Writes the file without a case. commit comes from the caller; without one there is no file."""
    if not commit:
        return Result(None, None)
    if not COMMIT.fullmatch(commit):
        raise RuntimeError("ROBOTELOS_COMMIT is not a full commit of 40 hexadecimal digits: use $(git rev-parse HEAD)")
    try:
        core_commit, sources = ((lab / name).read_text(encoding="ascii").strip()
                                for name in ("core-commit", "sources-sha256"))
    except FileNotFoundError:
        raise RuntimeError("the image of the runner does not say what the lab was built from: build it again") from None
    return Result(Path(directory) / FILE_NAME,
                  new_run(commit, f"sha256:{program_sha256}", core_commit, f"sha256:{sources}", {}))
