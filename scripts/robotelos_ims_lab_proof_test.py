# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

"""Tests of the parts of the IMS lab that need no Docker: python3 scripts/robotelos_ims_lab_proof_test.py"""

from pathlib import Path
import struct
import tempfile
import unittest

import robotelos_ims_lab_proof as proof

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


def traced(message, action="received"):
    # The form in which SIPp v3.8.0 writes a message trace (trace_sent and its counterpart in src/socket.cpp).
    return (f"{'-' * 47} 2026-12-16 15:00:00.000000\nTCP message {action} [{len(message)}] bytes:\n\n{message}\n")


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
        proof.check_refused({}, {REFUSED: 1, OWN_ACK: 1})
        proof.check_refused({}, {REFUSED: 2, ("dropped_own_ack", "unknown", "ACK"): 1, ANSWER: 1,
                                 ("dropped_via", "unknown", "INVITE"): 1})

    def test_the_500_case_fails(self):
        for name, after in {
            "nothing rose": {OWN_ACK: 1},
            "passed on as well": {REFUSED: 1, ORIG: 1, OWN_ACK: 1},
            "wrong direction": {("answered_500", "terminating", "INVITE"): 1, OWN_ACK: 1},
            "another method": {("answered_500", "originating", "BYE"): 1, OWN_ACK: 1},
        }.items():
            with self.subTest(name), self.assertRaisesRegex(RuntimeError, "call setups were counted as"):
                proof.check_refused({}, after)

    def test_the_500_case_needs_the_confirmation_of_the_core(self):
        for after in ({REFUSED: 1}, {REFUSED: 1, ("dropped_own_ack", "originating", "INVITE"): 1},
                      {REFUSED: 1, ("dropped_route", "originating", "ACK"): 1}):
            with self.subTest(after), self.assertRaisesRegex(RuntimeError, "dropped_own_ack"):
                proof.check_refused({}, {**after, ANSWER: 1})

    def test_a_counter_that_falls_fails(self):
        for after in ({ORIG: 1}, {}):
            with self.subTest(after), self.assertRaisesRegex(RuntimeError, "fell"):
                proof.check_not_asked({ORIG: 2}, after)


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
