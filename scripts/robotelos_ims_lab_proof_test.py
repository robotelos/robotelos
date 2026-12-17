# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

"""Tests of the parts of the IMS lab that need no Docker: python3 scripts/robotelos_ims_lab_proof_test.py"""

from datetime import datetime, timedelta
from pathlib import Path
import struct
import tempfile
import unittest

import robotelos_ims_lab_proof as proof
from robotelos_ims_lab_result import LabError

TOKEN = "5f1d9c0a7b3e4d21"
HOST = "robotelos-ims-as"
PORT = 5090
AS_VIA = f"Via: SIP/2.0/UDP {HOST}:{PORT};branch=z9hG4bKas"
CORE_VIA = "Via: SIP/2.0/UDP 172.22.0.20:6060;branch=z9hG4bKcore"

ORIG = ("forwarded_request", "originating", "INVITE")
TERM = ("forwarded_request", "terminating", "INVITE")
ANSWER = ("forwarded_response", "unknown", "INVITE")
REFUSED = ("answered_500", "originating", "INVITE")
OWN_ACK = ("dropped_own_ack", "originating", "ACK")


def invite(token=TOKEN, vias=(CORE_VIA,)):
    return "\r\n".join(["INVITE sip:callee@lab SIP/2.0", *vias, f"Call-ID: {token}-1@172.22.0.18",
                        "CSeq: 1 INVITE", "Content-Length: 0", "", ""])


def request(method, token=TOKEN, vias=(CORE_VIA,)):
    return "\r\n".join([f"{method} sip:phone@lab SIP/2.0", *vias, f"Call-ID: {token}-1@172.22.0.18",
                        f"CSeq: 2 {method}", "Content-Length: 0", "", ""])


def final(status, method="INVITE", token=TOKEN):
    return "\r\n".join([f"SIP/2.0 {status} Text", CORE_VIA, f"Call-ID: {token}-1@172.22.0.18", f"CSeq: 1 {method}", "", ""])


def traced(message, action="received", at="2026-12-16 15:00:00.000000"):
    # The form in which SIPp v3.8.0 writes a message trace (trace_sent and its counterpart in src/socket.cpp).
    return (f"{'-' * 47} {at}\nTCP message {action} [{len(message)}] bytes:\n\n{message}\n")


def packet(payload, source="172.22.0.20", destination="172.22.0.22", port=PORT, offset=0, more=False, protocol=17):
    udp = struct.pack("!HHHH", 6060, port, 8 + len(payload), 0) + payload
    flags = (0x2000 if more else 0) | offset
    return struct.pack("!BBHHHBBH4s4s", 0x45, 0, 20 + len(udp), 1, flags, 64, protocol, 0,
                       bytes(map(int, source.split("."))), bytes(map(int, destination.split(".")))) + udp


class Settings(unittest.TestCase):
    def test_the_settings_come_from_the_address_in_the_filter_rule(self):
        self.assertEqual(proof.as_settings("sip:as.lab:5070", "10.0.0.8", "10.0.0.9", "ims.lab"), {
            "ROBOTELOS_IMS_AS_LISTEN": "10.0.0.8:5070",
            "ROBOTELOS_IMS_AS_HOST": "as.lab",
            "ROBOTELOS_IMS_AS_PEERS": "scscf.ims.lab=10.0.0.9:6060",
            "ROBOTELOS_IMS_AS_INSECURE_UDP": "true",
            "ROBOTELOS_IMS_AS_HEALTH_LISTEN": "127.0.0.1:8091",
            "ROBOTELOS_IMS_AS_DRAIN": "0s",
        })

    def test_the_500_case_replaces_only_the_host(self):
        usual = proof.as_settings("sip:as.lab:5070", "10.0.0.8", "10.0.0.9", "ims.lab")
        wrong = proof.as_settings("sip:as.lab:5070", "10.0.0.8", "10.0.0.9", "ims.lab", host="wrong.invalid")
        self.assertEqual(wrong, usual | {"ROBOTELOS_IMS_AS_HOST": "wrong.invalid"})

    def test_another_form_of_address_is_refused(self):
        for uri in ("sip:as.lab", "sips:as.lab:5070", "sip:user@as.lab:5070", "sip:as.lab:5070;lr", "sip:as.lab:x"):
            with self.subTest(uri), self.assertRaisesRegex(RuntimeError, "sip:host:port"):
                proof.as_address(uri)


class Counters(unittest.TestCase):
    HEAD = "# HELP robotelos_ims_as_messages_total text\n# TYPE robotelos_ims_as_messages_total counter\n"
    LINE = 'robotelos_ims_as_messages_total{result="forwarded_request",direction="originating",method="INVITE"} 12\n'

    def test_counters_are_read_and_others_are_left_out(self):
        self.assertEqual(proof.parse_counters(self.HEAD + self.LINE + "robotelos_ims_as_read_errors_total 3\n"), {ORIG: 12})

    def test_a_fresh_server_has_none(self):
        self.assertEqual(proof.parse_counters(self.HEAD + "robotelos_ims_as_read_errors_total 0\n"), {})

    def test_an_unexpected_line_of_the_counter_fails(self):
        for line in (self.LINE.replace("method=", "verb="), self.LINE.replace("12", "1.5"), self.LINE.replace("12", "-1"),
                     self.LINE.replace('",method="INVITE"', '"'), "robotelos_ims_as_messages_total 4\n"):
            with self.subTest(line), self.assertRaisesRegex(RuntimeError, "unexpected counter line"):
                proof.parse_counters(self.HEAD + line)

    def test_a_repeated_counter_fails(self):
        with self.assertRaisesRegex(RuntimeError, "unexpected counter line"):
            proof.parse_counters(self.HEAD + self.LINE + self.LINE)

    def test_a_page_without_the_counter_fails(self):
        with self.assertRaisesRegex(RuntimeError, "does not describe"):
            proof.parse_counters("")

    def test_a_late_counter_is_waited_for(self):
        now = [0.0]

        def read():
            if now[0] < 0.8:
                return {ORIG: 1}
            return {ORIG: 1, ANSWER: 1} if now[0] < 1.6 else {ORIG: 1, ANSWER: 2}

        self.assertEqual(proof.settled(read, lambda: now[0], lambda s: now.__setitem__(0, now[0] + s)), {ORIG: 1, ANSWER: 2})
        self.assertGreaterEqual(now[0], 2.6)

    def test_counters_that_never_rest_fail(self):
        now = [0.0]
        with self.assertRaisesRegex(RuntimeError, "did not come to rest"):
            proof.settled(lambda: {ORIG: int(now[0] * 10)}, lambda: now[0], lambda s: now.__setitem__(0, now[0] + s))


class Trace(unittest.TestCase):
    def check(self, trace, through, hosts=(HOST,)):
        proof.check_callee(trace, TOKEN, hosts, PORT, through)

    def test_the_via_of_the_as_decides(self):
        through, direct = traced(invite(vias=(CORE_VIA, AS_VIA))), traced(invite())
        self.check(through, True)
        self.check(direct, False)
        with self.assertRaisesRegex(RuntimeError, "has no Via"):
            self.check(direct, True)
        with self.assertRaisesRegex(RuntimeError, "has a Via"):
            self.check(through, False)

    def test_no_invite_fails_in_both_directions(self):
        other = traced("ACK sip:callee@lab SIP/2.0\r\nCall-ID: " + TOKEN + "-1@x\r\n" + AS_VIA + "\r\n\r\n")
        for trace in ("", other):
            for through in (True, False):
                with self.subTest(trace=trace, through=through), self.assertRaisesRegex(RuntimeError, "no INVITE of this call"):
                    self.check(trace, through)

    def test_an_invite_of_another_call_does_not_count(self):
        other = traced(invite(token="other", vias=(CORE_VIA, AS_VIA)))
        for through in (True, False):
            with self.subTest(through), self.assertRaisesRegex(RuntimeError, "no INVITE of this call"):
                self.check(other, through)
        self.check(other + traced(invite()), False)

    def test_a_longer_token_is_another_call(self):
        with self.assertRaisesRegex(RuntimeError, "no INVITE of this call"):
            self.check(traced(invite(token="x" + TOKEN)) + traced(invite(token=TOKEN + "0")), False)

    def test_a_sent_invite_does_not_count(self):
        with self.assertRaisesRegex(RuntimeError, "no INVITE of this call"):
            self.check(traced(invite(), "sent"), False)

    def test_a_repeated_invite_must_agree(self):
        through, direct = traced(invite(vias=(CORE_VIA, AS_VIA))), traced(invite())
        self.check(through + through, True)
        self.check(direct + direct, False)
        with self.assertRaisesRegex(RuntimeError, "has no Via"):
            self.check(through + direct, True)
        with self.assertRaisesRegex(RuntimeError, "has a Via"):
            self.check(direct + through, False)

    def test_the_via_is_found_in_every_form(self):
        for via in (f"v: SIP/2.0/UDP {HOST}:{PORT};branch=z9", f"VIA:SIP/2.0/UDP {HOST.upper()}:{PORT}",
                    f"{CORE_VIA}, SIP/2.0/UDP {HOST}:{PORT};branch=z9", f"Via:\r\n SIP/2.0/UDP {HOST}:{PORT};branch=z9"):
            with self.subTest(via):
                self.check(traced(invite(vias=(via,))), True)

    def test_a_similar_via_is_not_the_as(self):
        for via in (f"Via: SIP/2.0/UDP x{HOST}:{PORT}", f"Via: SIP/2.0/UDP {HOST}:{PORT}0", f"Via: SIP/2.0/TCP {HOST}:{PORT}",
                    f"Via: SIP/2.0/UDP 10.0.0.1;received={HOST}:{PORT}", f"X-Via: SIP/2.0/UDP {HOST}:{PORT}",
                    f"Via: SIP/2.0/UDP {HOST}.lab:{PORT}"):
            with self.subTest(via):
                self.check(traced(invite(vias=(via,))), False)

    def test_absence_covers_every_name(self):
        trace = traced(invite(vias=(f"Via: SIP/2.0/UDP wrong.invalid:{PORT}",)))
        with self.assertRaisesRegex(RuntimeError, "wrong.invalid"):
            self.check(trace, False, (HOST, "wrong.invalid"))


class Verdicts(unittest.TestCase):
    def test_a_working_call(self):
        proof.check_passed({}, {ORIG: 1, ANSWER: 1}, "originating")
        proof.check_passed({ORIG: 1, ANSWER: 2}, {ORIG: 1, ANSWER: 4, TERM: 3}, "terminating")
        # The ACK of the 486 also passes the server. Only call setups count here.
        proof.check_passed({}, {ORIG: 1, ANSWER: 1, ("forwarded_request", "originating", "ACK"): 1}, "originating")

    def test_a_working_call_fails(self):
        for name, after in {
            "nothing rose": {},
            "wrong direction": {TERM: 1, ANSWER: 1},
            "both directions": {ORIG: 1, TERM: 1, ANSWER: 1},
            "no direction": {("forwarded_request", "unknown", "INVITE"): 1, ANSWER: 1},
            "refused as well": {ORIG: 1, REFUSED: 1, ANSWER: 1},
            "only another method": {("forwarded_request", "originating", "ACK"): 1, ANSWER: 1},
        }.items():
            with self.subTest(name), self.assertRaisesRegex(RuntimeError, "call setups were counted as"):
                proof.check_passed({}, after, "originating")

    def test_a_working_call_needs_an_answer_through_the_server(self):
        with self.assertRaisesRegex(RuntimeError, "no answer came back"):
            proof.check_passed({ANSWER: 1}, {ANSWER: 1, ORIG: 1}, "originating")

    def test_a_call_without_a_rule(self):
        proof.check_not_asked({ORIG: 1}, {ORIG: 1})
        proof.check_not_asked({ORIG: 1, ANSWER: 1}, {ORIG: 1, ANSWER: 2})
        for key in (ORIG, TERM, REFUSED, ("dropped_via", "unknown", "INVITE")):
            with self.subTest(key), self.assertRaisesRegex(RuntimeError, "call setups were counted as"):
                proof.check_not_asked({}, {key: 1})

    def test_a_dropped_request_is_also_asked(self):
        # The product does not read the method of these requests.
        for result in ("dropped_untrusted", "dropped_malformed"):
            key = (result, "unknown", "unknown")
            with self.subTest(result), self.assertRaisesRegex(RuntimeError, "dropped a request"):
                proof.check_not_asked({key: 1}, {key: 2})
            proof.check_not_asked({key: 1}, {key: 1})

    def test_the_500_case(self):
        proof.check_refused({}, {REFUSED: 1, OWN_ACK: 1}, "originating")
        proof.check_refused({}, {REFUSED: 2, ("dropped_own_ack", "unknown", "ACK"): 1, ANSWER: 1,
                                 ("dropped_via", "unknown", "INVITE"): 1}, "originating")

    def test_the_500_case_of_a_call_to_the_subscriber(self):
        refused = ("answered_500", "terminating", "INVITE")
        proof.check_refused({}, {refused: 1, OWN_ACK: 1}, "terminating")
        for after in ({REFUSED: 1, OWN_ACK: 1}, {refused: 1, TERM: 1, OWN_ACK: 1}):
            with self.subTest(after), self.assertRaisesRegex(RuntimeError, "call setups were counted as"):
                proof.check_refused({}, after, "terminating")

    def test_the_500_case_fails(self):
        for name, after in {
            "nothing rose": {OWN_ACK: 1},
            "passed on as well": {REFUSED: 1, ORIG: 1, OWN_ACK: 1},
            "wrong direction": {("answered_500", "terminating", "INVITE"): 1, OWN_ACK: 1},
            "another method": {("answered_500", "originating", "BYE"): 1, OWN_ACK: 1},
        }.items():
            with self.subTest(name), self.assertRaisesRegex(RuntimeError, "call setups were counted as"):
                proof.check_refused({}, after, "originating")

    def test_the_500_case_needs_the_confirmation_of_the_core(self):
        for after in ({REFUSED: 1}, {REFUSED: 1, ("dropped_own_ack", "originating", "INVITE"): 1},
                      {REFUSED: 1, ("dropped_route", "originating", "ACK"): 1}):
            with self.subTest(after), self.assertRaisesRegex(RuntimeError, "dropped_own_ack"):
                proof.check_refused({}, {**after, ANSWER: 1}, "originating")

    def test_a_counter_that_falls_fails(self):
        for after in ({ORIG: 1}, {}):
            with self.subTest(after), self.assertRaisesRegex(RuntimeError, "fell"):
                proof.check_not_asked({ORIG: 2}, after)


class SetupOnly(unittest.TestCase):
    def test_one_direction(self):
        proof.check_setup_only({}, {ORIG: 1, ANSWER: 3}, {"originating"})
        # Counters of earlier calls do not count, and a repeat over UDP may raise one by more.
        proof.check_setup_only({OWN_ACK: 1, TERM: 1, ANSWER: 2}, {OWN_ACK: 1, TERM: 3, ANSWER: 7}, {"terminating"})

    def test_both_directions(self):
        proof.check_setup_only({}, {ORIG: 1, TERM: 1, ANSWER: 6}, {"originating", "terminating"})

    def test_every_later_message_at_the_server_is_named(self):
        for method in ("ACK", "BYE", "UPDATE", "PRACK", "CANCEL"):
            for result, direction in (("forwarded_request", "unknown"), ("forwarded_request", "originating"),
                                      ("forwarded_response", "unknown"), ("answered_500", "unknown"),
                                      ("dropped_route", "unknown")):
                after = {ORIG: 1, ANSWER: 3, (result, direction, method): 1}
                with self.subTest(method=method, result=result), self.assertRaisesRegex(
                        RuntimeError, f"counted more than .*{result} {direction} {method}"):
                    proof.check_setup_only({}, after, {"originating"})

    def test_a_dropped_message_fails(self):
        for key in (("dropped_untrusted", "unknown", "unknown"), ("dropped_malformed", "unknown", "unknown"),
                    ("dropped_via", "unknown", "INVITE")):
            with self.subTest(key), self.assertRaisesRegex(RuntimeError, f"counted more than .*{key[0]}"):
                proof.check_setup_only({}, {ORIG: 1, ANSWER: 3, key: 1}, {"originating"})

    def test_a_direction_too_many_fails(self):
        with self.assertRaisesRegex(RuntimeError, "counted more than .*terminating INVITE"):
            proof.check_setup_only({}, {ORIG: 1, TERM: 1, ANSWER: 6}, {"originating"})

    def test_a_direction_or_the_answer_that_is_missing_fails(self):
        with self.assertRaisesRegex(RuntimeError, "did not count .*terminating INVITE"):
            proof.check_setup_only({}, {ORIG: 1, ANSWER: 3}, {"originating", "terminating"})
        with self.assertRaisesRegex(RuntimeError, "did not count .*forwarded_response unknown INVITE"):
            proof.check_setup_only({ANSWER: 1}, {ORIG: 1, ANSWER: 1}, {"originating"})

    def test_a_call_that_the_server_did_not_see_proves_nothing(self):
        for name, after in {"nothing": {ORIG: 4}, "only an ACK": {ORIG: 4, ("forwarded_request", "unknown", "ACK"): 1}}.items():
            with self.subTest(name), self.assertRaisesRegex(RuntimeError, "the proof is missing"):
                proof.check_setup_only({ORIG: 4}, after, {"originating"})


class Cancelled(unittest.TestCase):
    AFTER = {ORIG: 1, ANSWER: 3, ("forwarded_request", "unknown", "CANCEL"): 1,
             ("forwarded_response", "unknown", "CANCEL"): 1, ("forwarded_request", "unknown", "ACK"): 1}

    def test_the_server_passes_the_cancel_on(self):
        proof.check_cancelled({}, self.AFTER, "originating")

    def test_every_message_is_needed(self):
        for key in set(self.AFTER) - {ORIG}:
            with self.subTest(key), self.assertRaisesRegex(RuntimeError, f"did not count .*{' '.join(key)}"):
                proof.check_cancelled({}, {k: v for k, v in self.AFTER.items() if k != key}, "originating")

    def test_anything_else_fails(self):
        for key in (("forwarded_request", "unknown", "BYE"), TERM, ("dropped_via", "unknown", "INVITE"), OWN_ACK):
            with self.subTest(key), self.assertRaisesRegex(RuntimeError, "counted more than"):
                proof.check_cancelled({}, self.AFTER | {key: 1}, "originating")

    def test_a_call_that_the_server_did_not_see_proves_nothing(self):
        with self.assertRaisesRegex(RuntimeError, "the proof is missing"):
            proof.check_cancelled({}, {}, "originating")

    def test_the_phone_must_be_told(self):
        proof.check_stopped_ringing(traced(invite()) + traced(request("CANCEL")), TOKEN)
        for name, trace in {"nothing": traced(invite()), "another call": traced(request("CANCEL", token="other")),
                            "its own": traced(request("CANCEL"), "sent")}.items():
            with self.subTest(name), self.assertRaisesRegex(RuntimeError, "the callee's trace has no CANCEL of this call"):
                proof.check_stopped_ringing(trace, TOKEN)


class Chain(unittest.TestCase):
    OURS = (HOST, PORT)
    NEXT = ("robotelos-ims-downstream", 5091)
    NEXT_VIA = f"Via: SIP/2.0/UDP {NEXT[0]}:{NEXT[1]};branch=z9hG4bKnext"
    MARKER = "X-Robotelos-Lab-Downstream: downstream"
    # The newest Via is the first one.
    PASSED = (CORE_VIA, MARKER, NEXT_VIA, CORE_VIA, AS_VIA, CORE_VIA)

    def check(self, trace, through_ours=True):
        proof.check_chain(trace, TOKEN, self.OURS, self.NEXT, through_ours)

    def test_the_next_service_got_the_call_after_ours(self):
        self.check(traced(invite(vias=self.PASSED)))
        self.check(traced(invite(vias=(self.MARKER, f"{self.NEXT_VIA}, {CORE_VIA[5:]}, {AS_VIA[5:]}"))))

    def test_the_next_service_alone(self):
        self.check(traced(invite(vias=(CORE_VIA, self.MARKER, self.NEXT_VIA))), through_ours=False)

    def test_a_chain_that_ends_after_our_server_fails(self):
        for through_ours in (True, False):
            with self.subTest(through_ours), self.assertRaisesRegex(RuntimeError, "the next service did not get the call"):
                self.check(traced(invite(vias=(CORE_VIA, AS_VIA))), through_ours)

    def test_the_next_service_needs_one_marker_and_one_via(self):
        for name, vias in {
            "no marker": (self.NEXT_VIA, AS_VIA),
            "no Via": (self.MARKER, CORE_VIA, AS_VIA),
            "the Via of another port": (self.MARKER, self.NEXT_VIA.replace("5091", "5060"), AS_VIA),
            "two markers": (self.MARKER, self.MARKER, self.NEXT_VIA, AS_VIA),
            "two Via entries": (self.MARKER, self.NEXT_VIA, self.NEXT_VIA, AS_VIA),
            "twice": (self.MARKER, self.NEXT_VIA, self.MARKER, self.NEXT_VIA, AS_VIA),
        }.items():
            with self.subTest(name), self.assertRaisesRegex(RuntimeError, "expected one of each"):
                self.check(traced(invite(vias=vias)))

    def test_the_wrong_order_fails(self):
        with self.assertRaisesRegex(RuntimeError, "before our Application Server"):
            self.check(traced(invite(vias=(AS_VIA, CORE_VIA, self.MARKER, self.NEXT_VIA))))

    def test_our_server_is_on_the_way_once_or_not_at_all(self):
        alone = (self.MARKER, self.NEXT_VIA, CORE_VIA)
        for vias, through_ours, problem in ((alone, True, "0 times, expected 1"), (self.PASSED, False, "1 times, expected 0"),
                                            ((*self.PASSED, AS_VIA), True, "2 times, expected 1")):
            with self.subTest(problem), self.assertRaisesRegex(RuntimeError, f"passed our Application Server {problem}"):
                self.check(traced(invite(vias=vias)), through_ours)

    def test_only_a_received_invite_of_this_call_counts(self):
        for name, trace in {"empty": "", "another call": traced(invite(token="other", vias=self.PASSED)),
                            "sent": traced(invite(vias=self.PASSED), "sent"),
                            "another method": traced(request("ACK", vias=self.PASSED))}.items():
            with self.subTest(name), self.assertRaisesRegex(RuntimeError, "no INVITE of this call"):
                self.check(trace)

    def test_every_invite_of_the_call_must_agree(self):
        with self.assertRaisesRegex(RuntimeError, "the next service did not get the call"):
            self.check(traced(invite(vias=self.PASSED)) + traced(invite(vias=(CORE_VIA, AS_VIA))))

    def test_the_description_names_the_hops_and_counts_the_served_users(self):
        served = ("P-Served-User: <sip:a@lab>;sescase=orig;regstate=reg",) * 2
        self.assertEqual(
            proof.describe_chain(traced(invite(vias=(*self.PASSED[:4], AS_VIA, *served))), TOKEN),
            "4 Via entries, the newest first (172.22.0.20:6060, robotelos-ims-downstream:5091, 172.22.0.20:6060, "
            "robotelos-ims-as:5090), and 2 P-Served-User headers")


class Control(unittest.TestCase):
    @staticmethod
    def failing(problem):
        raise RuntimeError(problem)

    def test_a_check_that_fails_as_planned(self):
        self.assertEqual(str(proof.check_fails("no call", self.failing, "there is no call here")), "there is no call here")

    def test_a_check_that_passes_is_no_control(self):
        with self.assertRaisesRegex(RuntimeError, "the control failed.*no call"):
            proof.check_fails("no call", lambda: None)

    def test_a_check_that_fails_for_another_reason_is_no_control(self):
        with self.assertRaisesRegex(RuntimeError, "the control failed.*another reason"):
            proof.check_fails("no call", self.failing, "another reason")


class RingsOnce(unittest.TestCase):
    SECOND = f"Via: SIP/2.0/UDP {HOST}:{PORT};received=172.22.0.22;branch=z9hG4bKtwo"

    def check(self, trace, passes=1):
        proof.check_rings_once(trace, TOKEN, HOST, PORT, passes)

    def test_one_invite_with_one_entry_for_each_pass(self):
        self.check(traced(invite(vias=(CORE_VIA, AS_VIA))))
        self.check(traced(invite(vias=(AS_VIA, CORE_VIA, self.SECOND))), 2)
        self.check(traced(invite(vias=(f"{AS_VIA}, {self.SECOND[5:]}",))), 2)

    def test_a_second_invite_fails_whatever_its_call_id_is(self):
        one = traced(invite(vias=(AS_VIA,)))
        for name, second in {"same": one, "other": traced(invite(token="other", vias=(AS_VIA,)))}.items():
            with self.subTest(name), self.assertRaisesRegex(RuntimeError, "the callee received 2 INVITEs"):
                self.check(one + second)

    def test_only_the_invite_of_this_call_counts(self):
        for trace in ("", traced(invite(token="other", vias=(AS_VIA,))), traced(invite(vias=(AS_VIA,)), "sent")):
            with self.subTest(trace), self.assertRaisesRegex(RuntimeError, "no INVITE of this call"):
                self.check(trace)

    def test_the_number_of_passes_must_agree(self):
        for vias, passes in (((CORE_VIA,), 1), ((AS_VIA, self.SECOND), 1), ((AS_VIA,), 2)):
            with self.subTest(vias), self.assertRaisesRegex(RuntimeError, f"passed the Application Server .* expected {passes}"):
                self.check(traced(invite(vias=vias)), passes)

    def test_the_same_branch_twice_is_one_pass(self):
        with self.assertRaisesRegex(RuntimeError, "expected 2"):
            self.check(traced(invite(vias=(AS_VIA, AS_VIA))), 2)


class Direct(unittest.TestCase):
    def test_a_message_without_the_server(self):
        proof.check_direct(traced(request("ACK")) + traced(request("BYE")), TOKEN, "BYE", HOST, PORT)

    def test_a_message_through_the_server_fails(self):
        for trace in (traced(request("ACK", vias=(CORE_VIA, AS_VIA))),
                      traced(request("ACK")) + traced(request("ACK", vias=(AS_VIA,)))):
            with self.assertRaisesRegex(RuntimeError, "a received ACK has a Via"):
                proof.check_direct(trace, TOKEN, "ACK", HOST, PORT)

    def test_a_message_that_did_not_arrive_fails(self):
        for trace in ("", traced(request("ACK")), traced(request("BYE"), "sent"), traced(request("BYE", token="other"))):
            with self.subTest(trace), self.assertRaisesRegex(RuntimeError, "no BYE of this call"):
                proof.check_direct(trace, TOKEN, "BYE", HOST, PORT)


class FailedCall(unittest.TestCase):
    def test_a_phone_that_was_not_reached_is_named_with_the_call(self):
        for name, trace in {"nothing": "", "another call": traced(invite(token="other"))}.items():
            with self.subTest(name):
                error = proof.failed_call("as-stopped", TOKEN, traced(final(408)), trace, "SIPp failed")
                self.assertIsInstance(error, proof.PhoneNotReached)
                self.assertEqual((error.token, error.status), (TOKEN, 408))
                self.assertEqual(str(error), f"the call as-stopped (Call-ID {TOKEN}-1) did not reach the phone: "
                                             "SIPp failed, and the caller received 408")

    def test_a_call_that_failed_later_is_another_error(self):
        error = proof.failed_call("as-stopped", TOKEN, "", traced(invite()), "SIPp failed")
        self.assertNotIsInstance(error, proof.PhoneNotReached)
        self.assertEqual(str(error), f"the call as-stopped (Call-ID {TOKEN}-1) reached the phone, but SIPp failed, "
                                     "and the caller received no final answer")


    def test_only_the_status_of_the_rule_ends_the_control(self):
        proof.check_ended_by_rule(proof.failed_call("ending", TOKEN, traced(final(555)), "", "SIPp failed"))
        for name, trace in {"not registered": traced(final(404)), "no answer": ""}.items():
            with self.subTest(name), self.assertRaisesRegex(RuntimeError, "not because of the rule"):
                proof.check_ended_by_rule(proof.failed_call("ending", TOKEN, trace, "", "SIPp failed"))


class Paused(unittest.TestCase):
    # /proc/<pid>/stat: the name may hold spaces and brackets. Field 3 is the state, field 22 the start time.
    STAT = "77 (robotelos (as) x) {} 1 77 77 0 -1 4194560 100 0 0 0 1 2 0 0 20 0 9 0 {} 1 2 3"

    def test_the_state_is_read(self):
        self.assertEqual(proof.process_state(self.STAT.format("T", 4711)), ("T", "4711"))

    def test_a_server_that_stayed_paused(self):
        paused = proof.process_state(self.STAT.format("T", 4711))
        proof.check_still_paused(paused, paused)

    def test_a_resumed_or_another_process_fails(self):
        paused = proof.process_state(self.STAT.format("T", 4711))
        for name, (state, start) in {"resumed": ("S", 4711), "running": ("R", 4711), "ended": ("Z", 4711),
                                     "another": ("T", 4712)}.items():
            with self.subTest(name), self.assertRaisesRegex(RuntimeError, "did not stay paused"):
                proof.check_still_paused(paused, proof.process_state(self.STAT.format(state, start)))

    def test_waiting_ends_with_the_condition_or_the_limit(self):
        now = [0.0]

        def sleep(seconds):
            now[0] += seconds

        proof.wait_until(lambda: now[0] >= 2, "the state did not come", lambda: now[0], sleep, 5)
        self.assertLess(now[0], 2.2)
        with self.assertRaisesRegex(RuntimeError, "the state did not come within 5 s"):
            proof.wait_until(lambda: False, "the state did not come", lambda: now[0], sleep, 5)


class Restarted(unittest.TestCase):
    START = datetime(2026, 12, 16, 15, 0, 0)
    FIRST = {ORIG: 1, ANSWER: 2}

    def at(self, seconds):
        return (self.START + timedelta(seconds=seconds)).isoformat(sep="T")

    def traces(self, answer=8.0):
        caller = traced(final(100), at=self.at(0.1)) + traced(final(180), at=self.at(0.3)) + traced(
            final(200), at=self.at(answer + 0.1))
        callee = (traced(invite(vias=(AS_VIA,)), at=self.at(0.2)) + traced(final(180), "sent", self.at(0.2))
                  + traced(final(200), "sent", self.at(answer)) + traced(request("ACK"), at=self.at(answer + 0.2))
                  + traced(request("BYE"), at=self.at(answer + 0.7)))
        return caller, callee

    def describe(self, traces=None, **changes):
        values = {"first_pid": 70, "second_pid": 80, "first": self.FIRST, "second": {ANSWER: 1},
                  "killed": self.START + timedelta(seconds=2), "ready": self.START + timedelta(seconds=2.5)} | changes
        return proof.describe_restart(proof.Restart(**values), *(traces or self.traces()), TOKEN)

    def test_ringing_means_that_both_phones_saw_the_180(self):
        caller, callee = self.traces()
        self.assertTrue(proof.is_ringing(caller, callee, TOKEN))
        self.assertFalse(proof.is_ringing("", callee, TOKEN))
        self.assertFalse(proof.is_ringing(caller, traced(invite()), TOKEN))
        self.assertFalse(proof.is_ringing(caller, traced(final(180)), TOKEN))  # the callee must have sent it
        self.assertFalse(proof.is_ringing(caller, callee, "other"))

    def test_a_connected_call_is_told(self):
        self.assertEqual(self.describe(), (
            "the call was connected through the new process, the caller received 200, and the callee received ACK and BYE. "
            "The new process was ready 0.5 s after the kill and 5.5 s before the phone answered. It counted: "
            "forwarded_response unknown INVITE"))

    def test_a_call_that_is_not_connected_is_told_and_not_judged(self):
        caller, callee = self.traces()
        caller = caller.replace("SIP/2.0 200", "SIP/2.0 408")
        callee = callee.split("-" * 47 + " " + self.at(8.2))[0]
        text = self.describe((caller, callee), second={})
        self.assertIn("the call was not connected, the caller received 408, and the callee received neither ACK nor BYE", text)
        self.assertIn("It counted: nothing", text)

    def test_a_caller_without_a_final_answer_is_told(self):
        _, callee = self.traces()
        self.assertIn("the caller received no final answer", self.describe(("", callee)))

    def test_connected_past_the_new_process_is_not_called_through_it(self):
        for second in ({}, {ANSWER: 1, ORIG: 1}):
            with self.subTest(second):
                self.assertIn("the call was connected, but not only by the answer through the new process",
                              self.describe(second=second))

    def test_a_first_process_that_did_not_pass_the_call_is_no_evidence(self):
        for first in ({}, {ORIG: 1}, {ANSWER: 1}, {TERM: 1, ANSWER: 1}):
            with self.subTest(first), self.assertRaisesRegex(RuntimeError, "proof is missing: the first process"):
                self.describe(first=first)

    def test_a_kill_before_the_180_is_no_evidence(self):
        with self.assertRaisesRegex(RuntimeError, "proof is missing: .*did not ring before the kill"):
            self.describe(killed=self.START + timedelta(seconds=0.1))

    def test_the_same_process_is_no_evidence(self):
        with self.assertRaisesRegex(RuntimeError, "proof is missing: .*same process"):
            self.describe(second_pid=70)

    def test_a_new_process_that_was_late_is_no_evidence(self):
        with self.assertRaisesRegex(RuntimeError, "proof is missing: .*not ready before the phone answered"):
            self.describe(ready=self.START + timedelta(seconds=8.1))

    def test_a_phone_that_did_not_answer_is_no_evidence(self):
        caller, callee = self.traces()
        with self.assertRaisesRegex(RuntimeError, "proof is missing: the phone sent no 200"):
            self.describe((caller, callee.replace("SIP/2.0 200", "SIP/2.0 486")))


class Open(unittest.TestCase):
    THROUGH, DIRECT = traced(invite(vias=(AS_VIA,))), traced(invite())

    def describe(self, callee, caller):
        return proof.describe_server_error(callee, caller, TOKEN, HOST, PORT)

    def test_what_happened_is_told_and_not_judged(self):
        self.assertEqual(self.describe(self.THROUGH + self.DIRECT, traced(final(100)) + traced(final(500))),
                         "the callee received 2 INVITEs (1. through the Application Server, 2. without it), "
                         "and the caller received 500")
        self.assertEqual(self.describe(self.THROUGH, traced(final(503))),
                         "the callee received 1 INVITE (1. through the Application Server), and the caller received 503")

    def test_no_invite_through_the_server_fails(self):
        for callee in ("", self.DIRECT):
            with self.subTest(callee), self.assertRaisesRegex(RuntimeError, "the proof is missing"):
                self.describe(callee, traced(final(500)))

    def test_no_final_answer_fails(self):
        for name, caller in {"nothing": "", "ringing": traced(final(180)), "another request": traced(final(200, "CANCEL")),
                             "another call": traced(final(500, token="other")), "sent": traced(final(500), "sent")}.items():
            with self.subTest(name), self.assertRaisesRegex(RuntimeError, "the caller received no final answer"):
                self.describe(self.THROUGH, caller)


class Capture(unittest.TestCase):
    SCSCF = "172.22.0.20"
    RUNNER = "172.22.0.22"

    def check(self, *packets):
        read = [proof.read_udp(p, PORT) for p in packets]
        proof.check_captured([p for p in read if p is not None], TOKEN, self.SCSCF, self.RUNNER)

    def test_the_invite_of_the_call(self):
        self.check(packet(invite(token="other").encode()), packet(invite().encode()))

    def test_a_first_fragment_with_the_call_id(self):
        self.check(packet(invite().encode(), more=True))

    def test_a_first_fragment_without_the_call_id(self):
        cut = invite().split("Call-ID")[0].encode()
        with self.assertRaisesRegex(RuntimeError, "first fragment"):
            self.check(packet(cut, more=True))

    def test_a_later_fragment_does_not_count(self):
        with self.assertRaisesRegex(RuntimeError, "no INVITE"):
            self.check(packet(invite().encode(), offset=185))

    def test_nothing_for_the_server(self):
        for name, packets in {"empty": (), "port": (packet(invite().encode(), port=5091),),
                              "protocol": (packet(invite().encode(), protocol=6),), "short": (b"\x45\x00",),
                              "IPv6": (b"\x60" + packet(invite().encode())[1:],),
                              "method": (packet(invite().replace("INVITE sip", "ACK sip").encode()),)}.items():
            with self.subTest(name), self.assertRaisesRegex(RuntimeError, "no INVITE"):
                self.check(*packets)

    def test_another_call(self):
        with self.assertRaisesRegex(RuntimeError, "another call"):
            self.check(packet(invite(token="other").encode()))

    def test_another_sender(self):
        with self.assertRaisesRegex(RuntimeError, "no INVITE"):
            self.check(packet(invite().encode(), source="172.22.0.19"))

    def test_another_receiver(self):
        # With the name of the server on the PyHSS container, the INVITE goes there.
        with self.assertRaisesRegex(RuntimeError, "no INVITE from 172.22.0.20 to 172.22.0.22"):
            self.check(packet(invite().encode(), destination="172.22.0.18"))

    def test_the_capture_can_be_kept_as_text(self):
        text = proof.datagram_text(proof.read_udp(packet(b"INVITE sip:x SIP/2.0\r\n", more=True), PORT))
        self.assertEqual(text, "172.22.0.20 -> 172.22.0.22 (first fragment)\nINVITE sip:x SIP/2.0\r\n\n")


class Observations(unittest.TestCase):
    """The result file names what went wrong by the code of the error, so each check needs the right one."""

    def test_each_check_gives_its_code(self):
        here, other = (HOST, PORT), ("robotelos-ims-downstream", 5091)
        through = traced(invite(vias=(AS_VIA, CORE_VIA)))
        past = traced(invite())
        started = datetime(2026, 12, 16, 15)
        clock = iter(range(100)).__next__
        datagram = proof.Datagram("core", "server", False, invite(token="other"))
        for expected, check, *arguments in (
            ("phone-not-reached", proof.check_callee, "", TOKEN, (HOST,), PORT, True),
            ("wrong-path", proof.check_callee, past, TOKEN, (HOST,), PORT, True),
            ("phone-not-reached", proof.check_rings_once, "", TOKEN, *here, 1),
            ("phone-rang-again", proof.check_rings_once, through + through, TOKEN, *here, 1),
            ("wrong-path", proof.check_rings_once, past, TOKEN, *here, 1),
            ("phone-not-reached", proof.check_chain, "", TOKEN, here, other, True),
            ("next-service-not-reached", proof.check_chain, through, TOKEN, here, other, True),
            ("wrong-counters", proof.check_passed, {}, {}, "originating"),
            ("wrong-counters", proof.check_passed, {}, {ORIG: 1}, "originating"),
            ("wrong-counters", proof.check_not_asked, {}, {("dropped_malformed", "unknown", "unknown"): 1}),
            ("wrong-counters", proof.check_refused, {}, {REFUSED: 1}, "originating"),
            ("wrong-counters", proof.risen, {ORIG: 1}, {}),
            ("proof-missing", proof.check_setup_only, {}, {}, {"originating"}),
            ("wrong-counters", proof.check_setup_only, {}, {ORIG: 1}, {"originating"}),
            ("wrong-counters", proof.check_setup_only, {}, {ORIG: 1, TERM: 1, ANSWER: 1}, {"originating"}),
            ("proof-missing", proof.check_direct, "", TOKEN, "BYE", *here),
            ("wrong-path", proof.check_direct, traced(request("BYE", vias=(AS_VIA,))), TOKEN, "BYE", *here),
            ("phone-rings-on", proof.check_stopped_ringing, "", TOKEN),
            ("proof-missing", proof.describe_server_error, past, "", TOKEN, *here),
            ("call-not-completed", proof.describe_server_error, through, "", TOKEN, *here),
            ("proof-missing", proof.describe_restart, proof.Restart(1, 2, {}, {}, started, started), "", "", TOKEN),
            ("proof-missing", proof.check_still_paused, proof.ProcessState("T", "1"), proof.ProcessState("S", "1")),
            ("proof-missing", proof.wait_until, lambda: False, "nothing rang", clock, lambda _: None, 3),
            ("proof-missing", proof.settled, lambda: {}, clock, lambda _: None, 50, 3),
            ("server-not-asked", proof.check_captured, [], TOKEN, "core", "server"),
            ("server-not-asked", proof.check_captured, [datagram], TOKEN, "core", "server"),
            ("phone-not-ready", proof.check_port_free, {"1"}, "the port"),
            ("phone-not-ready", proof.wait_for_listener, set, set, lambda: 1, "the port", clock, lambda _: None),
        ):
            with self.subTest(expected, check=check.__name__), self.assertRaises(LabError) as caught:
                check(*arguments)
            self.assertEqual(caught.exception.observation.value, expected)

    def test_a_call_that_failed_says_whether_it_reached_the_phone(self):
        for expected, trace in (("phone-not-reached", ""), ("call-not-completed", traced(invite()))):
            with self.subTest(expected):
                error = proof.failed_call("as-stopped", TOKEN, "", trace, "SIPp failed")
                self.assertEqual(error.observation.value, expected)


class Evidence(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.results = Path(directory.name)

    def test_every_run_gets_a_new_directory(self):
        run = proof.new_run(self.results, "20261217T090000Z-isc")
        self.assertEqual(run, self.results / "20261217T090000Z-isc")
        self.assertEqual(list(run.iterdir()), [])

    def test_the_directory_of_an_earlier_run_is_refused(self):
        (proof.new_run(self.results, "one") / "old.log").write_text("old")
        with self.assertRaisesRegex(RuntimeError, "one exists already"):
            proof.new_run(self.results, "one")

    def test_a_missing_results_directory_is_not_created(self):
        with self.assertRaises(FileNotFoundError):
            proof.new_run(self.results / "missing", "one")

    def test_a_name_stays_below_the_results(self):
        for name in ("", ".", "..", "../one", "/one", "a/b", "-x", "a b"):
            with self.subTest(name), self.assertRaisesRegex(RuntimeError, "name of a run"):
                proof.new_run(self.results, name)

    def test_every_phone_of_a_call_has_its_own_files(self):
        caller = proof.trace_files(self.results, "as-stopped-caller")
        callee = proof.trace_files(self.results, "as-stopped-callee")
        self.assertEqual(caller.errors, self.results / "as-stopped-caller-errors.log")
        self.assertEqual(caller.messages, self.results / "as-stopped-caller-messages.log")
        self.assertEqual(len({*caller, *callee}), 4)

    def test_a_trace_that_exists_is_not_read_again(self):
        for kind in ("errors", "messages"):
            with self.subTest(kind):
                trace = self.results / f"{kind}-caller-{kind}.log"
                trace.write_text("old")
                with self.assertRaisesRegex(RuntimeError, "exists already"):
                    proof.trace_files(self.results, f"{kind}-caller")


class FreshLab(unittest.TestCase):
    def test_an_empty_database_is_accepted(self):
        proof.check_fresh([])

    def test_a_used_lab_is_refused_and_the_reset_is_named(self):
        with self.assertRaisesRegex(RuntimeError, "2 subscribers.*down --volumes"):
            proof.check_fresh([{"imsi": "1"}, {"imsi": "2"}])

    def test_the_reset_of_the_lab_with_the_spoken_call_is_named_too(self):
        with self.assertRaises(RuntimeError) as caught:
            proof.check_fresh([{"imsi": "1"}])
        for files in ("-f deploy/ims-lab/compose.yaml", "-f deploy/ims-lab/compose.yaml -f deploy/ims-lab/compose.speech.yaml"):
            self.assertIn(f"'docker compose {files} down --volumes'", str(caught.exception))

    def test_an_answer_that_is_no_list_is_refused(self):
        for answer in (None, {}, {"result": "Failed"}, "", 0):
            with self.subTest(answer), self.assertRaisesRegex(RuntimeError, "did not list"):
                proof.check_fresh(answer)


class Listener(unittest.TestCase):
    # Two lines of /proc/net/tcp of the lab, read on 2026-12-17 while SIPp v3.8.0 ran with -i 172.22.0.18 -p 5099 -t t1.
    HEADER = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
    CALLEE = ("   4: 120016AC:13EB 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 4171062 1 "
              "00000000ff586d11 100 0 0 10 0\n")
    EVERYWHERE = CALLEE.replace("120016AC", "00000000").replace("4171062", "77")
    ADDRESS = ("172.22.0.18", 5099)

    def inodes(self, table, table6="", address=ADDRESS):
        return proof.listener_inodes(self.HEADER + table, self.HEADER + table6, *address)

    def test_the_callee_is_found_by_its_address(self):
        self.assertEqual(self.inodes(self.CALLEE), {"4171062"})

    def test_a_listener_on_all_addresses_takes_the_port_too(self):
        self.assertEqual(self.inodes(self.EVERYWHERE), {"77"})
        line = self.CALLEE.replace("120016AC", "0" * 32).replace("4171062", "78")
        self.assertEqual(self.inodes("", line), {"78"})

    def test_other_sockets_do_not_count(self):
        for name, table, address in (
            ("another port", self.CALLEE, ("172.22.0.18", 5098)),
            ("another address", self.CALLEE, ("172.22.0.19", 5099)),
            ("a connection of the port", self.CALLEE.replace(" 0A ", " 01 "), self.ADDRESS),
            ("nothing", "", self.ADDRESS),
        ):
            with self.subTest(name):
                self.assertEqual(self.inodes(table, address=address), set())

    def test_the_sockets_of_a_process(self):
        links = ("/dev/null", "pipe:[12]", "socket:[4171062]", "socket:[4171063]", "anon_inode:[eventpoll]")
        self.assertEqual(proof.socket_inodes(links), {"4171062", "4171063"})

    def wait(self, found, status=None, steps=200):
        ticks = iter(range(steps))
        answers = iter(found)
        proof.wait_for_listener(lambda: next(answers, set()), lambda: {"4171062", "5"}, lambda: status,
                                "172.22.0.18:5099", lambda: next(ticks) * 0.05, lambda _: None)

    def test_ready_only_when_the_callee_itself_listens(self):
        asked = []

        def listening():
            asked.append(1)
            return {"4171062"} if len(asked) == 4 else set()

        proof.wait_for_listener(listening, lambda: {"4171062"}, lambda: None, "x", lambda: 0.0, lambda _: None)
        self.assertEqual(len(asked), 4)

    def test_a_callee_that_never_listens_is_named(self):
        with self.assertRaisesRegex(RuntimeError, "callee.*did not listen on 172.22.0.18:5099 within 5 s"):
            self.wait([])

    def test_a_foreign_listener_is_not_the_callee(self):
        with self.assertRaisesRegex(RuntimeError, "another process listens on 172.22.0.18:5099"):
            self.wait([set(), {"99"}])

    def test_a_callee_that_ended_is_reported(self):
        with self.assertRaisesRegex(RuntimeError, "callee.*ended with status 255 before it listened on 172.22.0.18:5099"):
            self.wait([], status=255)
        with self.assertRaisesRegex(RuntimeError, "ended with status 255"):
            self.wait([{"99"}], status=255)

    def test_a_port_in_use_is_refused_before_the_callee_starts(self):
        proof.check_port_free(set(), "172.22.0.18:5099")
        with self.assertRaisesRegex(RuntimeError, "172.22.0.18:5099.*callee.*another process"):
            proof.check_port_free({"99"}, "172.22.0.18:5099")


class CounterEvidence(unittest.TestCase):
    before = {("forwarded", "originating", "INVITE"): 1}

    def test_shows_both_readings(self):
        after = self.before | {("forwarded", "originating", "ACK"): 2}
        self.assertEqual(proof.describe_counters(self.before, after),
                         "forwarded originating ACK: 0 -> 2\nforwarded originating INVITE: 1 -> 1\n")

    def test_says_that_nothing_was_counted(self):
        self.assertEqual(proof.describe_counters({}, {}), "The server counted nothing.\n")

    def test_keeps_the_first_reading_when_the_server_died(self):
        text = proof.describe_counters(self.before, None)
        self.assertIn("could not be read", text)
        self.assertIn("forwarded originating INVITE: 1 -> ?", text)


if __name__ == "__main__":
    unittest.main()
