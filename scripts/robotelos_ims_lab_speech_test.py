# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

"""Tests of the files of the spoken call. They need no Docker: python3 scripts/robotelos_ims_lab_speech_test.py"""

import configparser
from dataclasses import replace
import json
import os
from pathlib import Path
import shlex
import stat
import tempfile
import unittest

import robotelos_ims_lab_speech as speech

DOMAIN = "ims.mnc001.mcc001.3gppnetwork.org"
ROUTE = f"<sip:orig@scscf.{DOMAIN}:6060;lr>"
PASSWORD = "0123456789abcdef" * 4
CALL = speech.SpokenCall(
    domain=DOMAIN, runner_ip="172.22.0.22", pcscf_ip="172.22.0.21", run="/results/20261217T120000Z-speech",
    registered={"user": ("001010000000001", 5092, ROUTE), "other": ("001010000000002", 5093, ROUTE),
                "room": ("001010000000003", 5094, ROUTE)},
    as_settings={"ROBOTELOS_IMS_AS_LISTEN": "172.22.0.22:5090"}, password=PASSWORD)


def environment(text):
    """Reads lines of NAME=value as a shell does."""
    return dict(line.split("=", 1) for line in shlex.split(text))


def sections(text):
    parser = configparser.ConfigParser(interpolation=None)
    parser.read_string(text)
    return {name: dict(parser[name]) for name in parser.sections()}


class Files(unittest.TestCase):
    def setUp(self):
        self.files = CALL.files()

    def test_the_phones_know_their_address_their_route_and_the_room(self):
        self.assertEqual(json.loads(self.files["phones.json"]), {
            "proxy": "172.22.0.21:5060",
            "room": f"sip:001010000000003@{DOMAIN}",
            "user": {"identity": f"sip:001010000000001@{DOMAIN}", "address": "172.22.0.22:5092", "route": ROUTE},
            "other": {"identity": f"sip:001010000000002@{DOMAIN}", "address": "172.22.0.22:5093", "route": ROUTE},
        })

    def test_the_phones_get_the_room_and_the_directory_of_the_run(self):
        self.assertEqual(environment(self.files["phone.env"]), {
            "ROBOTELOS_PHONE_FILE": "/speech/phones.json",
            "ROBOTELOS_PHONE_ARI": "http://127.0.0.1:8088/ari",
            "ROBOTELOS_PHONE_ARI_USER": "phone-lab",
            "ROBOTELOS_PHONE_ARI_PASSWORD": PASSWORD,
            "ROBOTELOS_PHONE_RECORDINGS": "/results/20261217T120000Z-speech/recordings",
        })

    def test_the_application_server_gets_its_settings(self):
        self.assertEqual(environment(self.files["ims-as.env"]), dict(CALL.as_settings))

    def test_values_are_quoted_for_the_shell(self):
        odd = "a b;$(touch x)'\"`y`"
        files = replace(CALL, run=f"/results/{odd}", as_settings={"ROBOTELOS_IMS_AS_HOST": odd}).files()
        self.assertEqual(environment(files["ims-as.env"]), {"ROBOTELOS_IMS_AS_HOST": odd})
        self.assertEqual(environment(files["phone.env"])["ROBOTELOS_PHONE_RECORDINGS"], f"/results/{odd}/recordings")

    def test_only_the_pcscf_may_call_the_room(self):
        pjsip = sections(self.files["asterisk/pjsip.conf"])
        identify = [section for section in pjsip.values() if section["type"] == "identify"]
        self.assertEqual(identify, [{"type": "identify", "endpoint": "core", "match": "172.22.0.21"}])
        self.assertEqual({section["protocol"]: section["bind"] for section in pjsip.values() if section["type"] == "transport"},
                         {"udp": "172.22.0.22:5094", "tcp": "172.22.0.22:5094"})

    def test_the_interface_of_asterisk_is_local_and_has_the_password(self):
        self.assertEqual(sections(self.files["asterisk/http.conf"])["general"]["bindaddr"], "127.0.0.1")
        self.assertEqual(sections(self.files["asterisk/ari.conf"])["phone-lab"]["password"], PASSWORD)

    def test_everybody_who_calls_enters_the_application_of_the_phones(self):
        self.assertIn("Stasis(robotelos-lab)", self.files["asterisk/extensions.conf"])

    def test_only_two_files_hold_the_password(self):
        self.assertEqual({name for name, text in self.files.items() if PASSWORD in text}, {"phone.env", "asterisk/ari.conf"})


class Refusals(unittest.TestCase):
    def refused(self, message, **changes):
        with self.assertRaisesRegex(RuntimeError, message) as caught:
            replace(CALL, **changes)
        self.assertNotIn(PASSWORD, str(caught.exception))

    def test_a_wrong_value_is_refused(self):
        self.refused("runner_ip", runner_ip="172.22.0.22\nmatch = 0.0.0.0/0")
        self.refused("pcscf_ip", pcscf_ip="0.0.0.0/0")
        self.refused("domain", domain="ims lab")
        self.refused("run", run="results/x")
        self.refused("run", run="/results/x\ny")
        self.refused("ROBOTELOS_IMS_AS_HOST", as_settings={"ROBOTELOS_IMS_AS_HOST": "a\nb"})
        self.refused("not a name", as_settings={"A B": "x"})

    def test_a_wrong_subscriber_is_refused(self):
        self.refused("user, other and room", registered={"user": CALL.registered["user"]})
        for wrong in (("1@x", 5092, ROUTE), ("001010000000001", 0, ROUTE), ("001010000000001", 5092, ""),
                      ("001010000000001", 5092, ROUTE + "\r\nX: y"), ("001010000000001", 5092, "sip:orig@scscf")):
            with self.subTest(wrong):
                self.refused("other", registered=CALL.registered | {"other": wrong})

    def test_a_wrong_password_is_refused_and_not_shown(self):
        for wrong in ("", "short", PASSWORD + "\n", PASSWORD.replace("0", "]")):
            with self.subTest(wrong), self.assertRaises(RuntimeError) as caught:
                replace(CALL, password=wrong)
            self.assertEqual(str(caught.exception), "the password of the room is not 64 hexadecimal digits")

    def test_the_password_is_not_in_the_text_of_the_object(self):
        self.assertNotIn(PASSWORD, f"{CALL} {CALL!r}")


class Writing(unittest.TestCase):
    def test_only_the_owner_reads_the_files_and_old_ones_are_replaced(self):
        with tempfile.TemporaryDirectory() as directory:
            old = Path(directory) / "phone.env"
            old.write_text("x" * 5000, encoding="utf-8")
            old.chmod(0o644)
            CALL.write(Path(directory))
            for name, text in CALL.files().items():
                file = Path(directory) / name
                self.assertEqual(file.read_text(encoding="utf-8"), text)
                if os.name == "posix":
                    self.assertEqual(stat.S_IMODE(file.stat().st_mode), 0o600, name)


if __name__ == "__main__":
    unittest.main()
