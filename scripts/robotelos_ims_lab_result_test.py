# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

"""Tests of the result file of the IMS lab. They need no Docker: python3 scripts/robotelos_ims_lab_result_test.py"""

from contextlib import contextmanager, redirect_stdout
import copy
import importlib.util
import io
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest import mock

import robotelos_ims_lab_proof as proof
import robotelos_ims_lab_result as lab_result
from robotelos_ims_lab_result import LabError, Observation

SCRIPTS = Path(__file__).parent
FIXTURE_FILE = SCRIPTS / "testdata/ims-lab/telephony-run.json"
COMMIT = "a" * 40
PROGRAM = "b" * 64
CORE_COMMIT = "c" * 40
SOURCES = "d" * 64
OPEN = {"call-callee-answers-503", "call-as-restarted-while-ringing"}
PASSED_WITH_THE_FIRST_SERVER = {"call-busy-originating", "call-busy-terminating", "call-busy-no-rule"}
UNDER_THE_CONTROL = {f"call-as-{state}-{side}" for state in ("stopped", "refusing", "paused")
                     for side in ("originating", "terminating")}
CHAIN = {"call-next-service-originating", "call-next-service-terminating", "call-next-service-only"}
PRIVATE = {
    "phone number": "5550101",
    "international number": "+4915550101",
    "address": "172.22.0.20",
    "SIP URI": "sip:5550101@ims.mnc001.mcc001.3gppnetwork.org",
    "Call-ID": "5f1d9c0a7b3e4d21-1@172.22.0.22",
    "start of a Call-ID": "5f1d9c0a7b3e4d21",
    "IMSI": "001010000000001",
    "domain": "ims.mnc001.mcc001.3gppnetwork.org",
    "message text": "INVITE sip:callee@lab SIP/2.0",
    "line after a good value": COMMIT + "\n",
}


class Files(unittest.TestCase):
    """Gives each test a directory for the run and one with what the image says about the lab."""

    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.run_directory, self.lab = Path(directory.name, "run"), Path(directory.name, "lab")
        self.run_directory.mkdir()
        self.lab.mkdir()
        (self.lab / "core-commit").write_text(f"{CORE_COMMIT}\n", encoding="ascii")
        (self.lab / "sources-sha256").write_text(f"{SOURCES}\n", encoding="ascii")

    def start(self, commit=COMMIT, program=PROGRAM):
        return lab_result.start(self.run_directory, commit, program, self.lab)

    def written(self):
        return json.loads((self.run_directory / "telephony-run.json").read_text(encoding="utf-8"))

    def cases(self):
        return self.written()["cases"]


class Start(Files):
    def test_the_file_exists_before_the_first_case(self):
        self.start()
        self.assertEqual(self.written(), {
            "version": 2, "catalog": 1, "environment": "ims-lab",
            "run": {"commit": COMMIT, "program_sha256": f"sha256:{PROGRAM}", "driver": "ims-lab-isc",
                    "fixture": "ims-lab-sipp-scenarios"},
            "ims_run": {"core": "kamailio", "core_commit": CORE_COMMIT, "lab_sources_sha256": f"sha256:{SOURCES}"},
            "cases": {},
        })

    def test_without_a_commit_the_proof_runs_without_a_file_and_says_how_to_get_one(self):
        for commit in (None, ""):
            with self.subTest(commit=commit):
                result = self.start(commit)
                with result.block(), result.case("call-busy-originating"):
                    pass
                self.assertEqual(list(self.run_directory.iterdir()), [])
                self.assertIn("No result file", result.describe())
                self.assertIn("ROBOTELOS_COMMIT=$(git rev-parse HEAD)", result.describe())

    def test_the_file_is_named(self):
        self.assertIn(str(self.run_directory / "telephony-run.json"), self.start().describe())

    def test_a_wrong_commit_is_refused_and_not_repeated(self):
        for commit in ("main", COMMIT[:12], COMMIT.upper(), f"{COMMIT}\n", *PRIVATE.values()):
            with self.subTest(commit=commit), self.assertRaisesRegex(RuntimeError, "ROBOTELOS_COMMIT") as caught:
                self.start(commit)
            self.assertNotIn(commit, str(caught.exception))
            self.assertEqual(list(self.run_directory.iterdir()), [])

    def test_an_image_that_does_not_know_its_sources_is_named(self):
        (self.lab / "core-commit").unlink()
        with self.assertRaisesRegex(RuntimeError, "build"):
            self.start()


class Privacy(Files):
    def test_no_field_takes_a_private_value(self):
        self.start()
        good = self.written()
        good["cases"] = {"call-busy-originating": {"outcome": "pass"},
                         "call-busy-terminating": {"outcome": "fail", "observation": "wrong-path"},
                         "call-callee-answers-503": {"outcome": "open", "reason": "recorded and not judged yet"}}
        lab_result.check(good)
        fields = [("version",), ("catalog",), ("environment",), *(("run", name) for name in good["run"]),
                  *(("ims_run", name) for name in good["ims_run"]), ("cases", "call-busy-originating", "outcome"),
                  ("cases", "call-busy-terminating", "observation"), ("cases", "call-callee-answers-503", "reason"),
                  # Values in a place that has none.
                  ("note",), ("run", "note"), ("ims_run", "note"), ("cases", "call-busy-originating", "reason"),
                  ("cases", "call-busy-originating", "observation"), ("cases", "call-busy-terminating", "reason")]
        for *parents, name in fields:
            for what, value in PRIVATE.items():
                for text in (value, f"sha256:{value}"):
                    with self.subTest(field=(*parents, name), value=what):
                        bad = copy.deepcopy(good)
                        place = bad
                        for parent in parents:
                            place = place[parent]
                        place[name] = text
                        with self.assertRaises(RuntimeError) as caught:
                            lab_result.check(bad)
                        self.assertNotIn(value, str(caught.exception))

    def test_no_case_has_a_private_name(self):
        result = self.start()
        for what, value in PRIVATE.items():
            with self.subTest(what):
                bad = self.written()
                bad["cases"][value] = {"outcome": "pass"}
                with self.assertRaises(RuntimeError):
                    lab_result.check(bad)
                with self.assertRaises(RuntimeError), result.case(value):
                    self.fail("the case ran")
        self.assertEqual(self.cases(), {})

    def test_the_text_of_an_error_does_not_reach_the_file(self):
        for what, value in PRIVATE.items():
            for error in (LabError(Observation.WRONG_PATH, value), RuntimeError(value), ValueError(value)):
                with self.subTest(what, error=type(error).__name__):
                    result = self.start()
                    with self.assertRaises(type(error)), result.case("call-busy-originating"):
                        raise error
                    self.assertNotIn(value, (self.run_directory / "telephony-run.json").read_text(encoding="utf-8"))

    def test_an_observation_is_not_free_text(self):
        with self.assertRaises(ValueError):
            LabError("sip:5550101@lab", "text")


class Outcomes(Files):
    def test_an_open_case_never_passes_and_no_other_is_open(self):
        run = self.start().run
        for case in lab_result.CASES:
            allowed = {"outcome": "open", "reason": "recorded and not judged yet"}, {"outcome": "pass"}
            good, bad = allowed if case in OPEN else allowed[::-1]
            with self.subTest(case):
                lab_result.check(run | {"cases": {case: good}})
                with self.assertRaises(RuntimeError):
                    lab_result.check(run | {"cases": {case: bad}})

    def test_the_observation_is_the_code_of_the_error(self):
        for error, observation in ((LabError(Observation.PHONE_RANG_AGAIN, "x"), "phone-rang-again"),
                                   (proof.PhoneNotReached("x", "token", 500), "phone-not-reached"),
                                   (RuntimeError("phone-not-reached"), "unexpected-error"),
                                   (OSError(5, "wrong-path"), "unexpected-error")):
            with self.subTest(observation):
                with self.assertRaises(type(error)), self.start().case("call-busy-originating"):
                    raise error
                self.assertEqual(self.cases(), {"call-busy-originating": {"outcome": "fail", "observation": observation}})

    def test_a_pass_waits_for_the_end_of_every_block_around_it(self):
        result = self.start()
        with result.block():
            with result.case("call-busy-originating"):
                pass
            with result.block():
                with result.case("call-busy-terminating"):
                    pass
                self.assertEqual(self.cases(), {})
            self.assertEqual(self.cases(), {"call-busy-terminating": {"outcome": "pass"}})
        self.assertEqual(set(self.cases()), {"call-busy-originating", "call-busy-terminating"})

    def test_an_error_after_the_cases_of_a_block_takes_their_pass_back(self):
        result = self.start()
        with self.assertRaises(ValueError), result.block():
            with result.case("call-busy-originating"):
                pass
            with result.case("call-callee-answers-503"):
                pass
            raise ValueError
        self.assertEqual(self.cases(), {case: {"outcome": "fail", "observation": "control-failed"}
                                        for case in ("call-busy-originating", "call-callee-answers-503")})

    def test_a_case_that_waits_is_missing_when_another_one_fails(self):
        result = self.start()
        with self.assertRaises(ValueError), result.block():
            with result.case("call-busy-originating"):
                pass
            with result.case("call-busy-terminating"):
                raise ValueError
        self.assertEqual(self.cases(), {"call-busy-terminating": {"outcome": "fail", "observation": "unexpected-error"}})

    def test_an_interrupted_case_is_missing(self):
        result = self.start()
        with self.assertRaises(KeyboardInterrupt), result.block():
            with result.case("call-busy-originating"):
                pass
            with result.case("call-busy-terminating"):
                raise KeyboardInterrupt
        self.assertEqual(self.cases(), {})

    def test_a_case_runs_once(self):
        result = self.start()
        with result.case("call-busy-originating"):
            pass
        with self.assertRaises(RuntimeError), result.case("call-busy-originating"):
            self.fail("the case ran again")

    def test_a_write_that_fails_leaves_the_earlier_file(self):
        result = self.start()
        with result.case("call-busy-originating"):
            pass
        before = self.written()
        with self.assertRaises(OSError), mock.patch("os.replace", side_effect=OSError):
            with result.case("call-busy-terminating"):
                pass
        self.assertEqual(self.written(), before)


def load_driver():
    """Loads the proof without PyHSS and lxml, which only the container has."""
    spec = importlib.util.spec_from_file_location("ims_lab_driver", SCRIPTS / "test-ims-cx-profiles.py")
    driver = importlib.util.module_from_spec(spec)
    with mock.patch.dict(sys.modules, {"lxml": mock.MagicMock()}):
        spec.loader.exec_module(driver)
    return driver


class Lab:
    """Stands for the core, the phones and the server. Every use of one of them is a step, and one step can fail."""

    def __init__(self, driver, file, fault=None, error=None):
        self.driver, self.file, self.fault, self.error = driver, file, fault, error
        self.steps, self.files, self.stopped = [], [], False

    def step(self, name):
        self.files.append(json.loads(self.file.read_text(encoding="utf-8"))["cases"])
        self.steps.append(name)
        if len(self.steps) == self.fault:
            raise self.error

    def returns(self, name, value):
        def call(*_arguments, **_named):
            self.step(name)
            return value
        return call

    def around(self, name, value):
        @contextmanager
        def block(*_arguments, **_named):
            self.step(f"{name} begins")
            yield value
            self.step(f"{name} ends")
        return block

    def run_isc_call(self, _run, case, *_arguments, **_named):
        self.step(f"call {case}")
        if case == "as-stopped-ending":
            raise proof.PhoneNotReached("the phone was not reached", "token", 555)
        return self.driver.Call("token", "", "")

    def verify(self, run, result):
        checks = [name for name in vars(proof) if name.startswith(("check_", "describe_"))]
        phones = mock.Mock(**{"read.return_value": self.driver.Call("token", "", "")})
        with (mock.patch.multiple(proof, wait_until=self.returns("wait_until", None),
                                  **{name: self.returns(name, "text") for name in checks}),
              mock.patch.multiple(
                  self.driver, AS_BINARY=self.file, run_isc_call=self.run_isc_call,
                  verify_registration=self.returns("registration", "route"),
                  settled_counters=self.returns("counters", {}), stop_as=self.returns("stop", None),
                  wait_for_phones=self.returns("phones", None), placed_call=self.around("placed call", phones),
                  started_as=self.around("server", mock.Mock(pid=1)), paused_as=self.around("paused server", None),
                  Capture=self.around("capture", mock.Mock(datagrams=[]))),
              redirect_stdout(io.StringIO())):
            self.driver.verify_isc(run, "ims.lab", [(name, (), "1", "2") for name, _ in self.driver.PROFILES], result)


@mock.patch.dict(os.environ, {name: "127.0.0.1" for name in ("PYHSS_IP", "RUNNER_IP", "SCSCF_IP", "PCSCF_IP")})
class Proof(Files):
    """Runs the real order of the proof, with a lab that only counts."""

    @classmethod
    def setUpClass(cls):
        with mock.patch.dict(os.environ, {"PYHSS_IP": "127.0.0.1", "RUNNER_IP": "127.0.0.1"}):
            cls.driver = load_driver()

    def verify(self, fault=None, error=None):
        # Each run needs a file of its own.
        for file in self.run_directory.iterdir():
            file.unlink()
        result = self.start()
        lab = Lab(self.driver, self.run_directory / "telephony-run.json", fault, error)
        try:
            lab.verify(self.run_directory, result)
        except (LabError, ValueError) as caught:
            # The case of the restart wraps its error, and keeps the observation.
            if "5550101" not in str(caught):
                raise
            lab.stopped = True
        return lab

    def fault_at(self, name, number=1, error=None):
        steps = self.verify().steps
        positions = [at for at, step in enumerate(steps, start=1) if step == name]
        return self.verify(positions[number - 1], error or ValueError("5550101"))

    def failed(self):
        return {case: result["observation"] for case, result in self.cases().items() if result["outcome"] == "fail"}

    def test_a_full_run_writes_the_fixture_file_that_the_go_test_grades(self):
        lab = self.verify()
        self.assertGreater(len(lab.steps), 100)
        # A Go test writes the fixture, and it sorts the cases.
        self.assertEqual(json.loads((self.run_directory / "telephony-run.json").read_text(encoding="utf-8")),
                         json.loads(FIXTURE_FILE.read_text(encoding="utf-8")))
        self.assertEqual([file.name for file in self.run_directory.glob("telephony-run*")], ["telephony-run.json"])

    def test_an_error_at_any_step_never_looks_like_a_full_run(self):
        count = len(self.verify().steps)
        for error, observation in ((LabError(Observation.PROOF_MISSING, "5550101"), "proof-missing"),
                                   (ValueError("5550101"), "unexpected-error")):
            for number in range(1, count + 1):
                lab = self.verify(number, error)
                with self.subTest(step=f"{number} {lab.steps[-1]}", observation=observation):
                    self.assertTrue(lab.stopped)
                    later = [step for step in lab.steps[number:] if step.startswith(("call ", "server begins", "check_"))]
                    self.assertEqual(later, [], "the proof went on")
                    cases = self.cases()
                    self.assertTrue(self.failed() or set(lab_result.CASES) - cases.keys())
                    self.assertLessEqual(set(self.failed().values()), {observation, "control-failed"})
                    lab_result.check(self.written())
                    for case in OPEN & cases.keys():
                        self.assertNotEqual(cases[case]["outcome"], "pass")

    def test_the_file_of_a_proof_that_is_killed_has_no_pass_too_early(self):
        lab = self.verify()
        first_stop = lab.steps.index("stop")
        self.assertEqual(lab.files[first_stop], {})
        control = lab.steps.index("check_ended_by_rule")
        self.assertFalse(UNDER_THE_CONTROL & lab.files[control].keys())
        self.assertLess(PASSED_WITH_THE_FIRST_SERVER, lab.files[control].keys())
        chain_controls = [at for at, step in enumerate(lab.steps) if step == "check_fails"]
        self.assertEqual(len(chain_controls), 3)
        self.assertFalse(CHAIN & lab.files[chain_controls[-1]].keys())

    def test_a_server_that_does_not_stop_takes_its_passes_back(self):
        self.fault_at("stop")
        self.assertEqual(self.failed(), dict.fromkeys(PASSED_WITH_THE_FIRST_SERVER, "control-failed"))

    def test_the_failed_control_takes_the_cases_of_the_failing_server_back(self):
        for step in ("call as-stopped-ending", "check_ended_by_rule"):
            with self.subTest(step):
                self.fault_at(step)
                self.assertEqual(self.failed(), dict.fromkeys(UNDER_THE_CONTROL, "control-failed"))

    def test_a_failed_control_of_the_chain_takes_the_chain_back(self):
        for number in (1, 2, 3):
            with self.subTest(number):
                self.fault_at("check_fails", number)
                self.assertEqual(self.failed(), dict.fromkeys(CHAIN, "control-failed"))

    def test_a_failed_case_is_named(self):
        self.fault_at("call answered-bypass-to-terminating-callee-ends",
                      error=LabError(Observation.CALL_NOT_COMPLETED, "5550101"))
        self.assertEqual(self.failed(), {"call-answered-terminating-callee-hangs-up": "call-not-completed"})


if __name__ == "__main__":
    unittest.main()
