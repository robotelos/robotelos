# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

"""Provision synthetic iFCs in the pinned PyHSS lab, read them back over Cx, and place calls over the core.

It runs in the container "runner" of deploy/ims-lab: test-ims-cx-profiles.py <Cx schema> <directory of this run> <mode>
"""

from contextlib import contextmanager, suppress
from datetime import datetime
from enum import IntEnum
import hashlib
import json
import os
import re
from pathlib import Path
import secrets
import signal
import socket
import subprocess
import sys
import threading
import time
from typing import NamedTuple
from urllib.error import URLError
from urllib.request import Request, urlopen
from lxml import etree as ET

import robotelos_ims_lab_proof as proof
import robotelos_ims_lab_result as lab_result
import robotelos_ims_lab_speech as speech
from robotelos_ims_lab_result import LabError, Observation


AS_URI = "sip:robotelos-ims-as:5090"
# The service after ours in the chain. The name and the port are also in deploy/ims-lab/downstream.cfg.
DOWNSTREAM_URI = "sip:robotelos-ims-downstream:5091"
# DefaultHandling: what the core does with the call when the Application Server fails.
CONTINUE_SERVICE_CHAIN = "0"
END_CALL = "1"
AS_BINARY = Path("/usr/local/bin/robotelos-ims-as")
SCRIPTS = Path(__file__).parent
SCENARIOS = SCRIPTS / "testdata/ims-lab"
PYHSS_API = f"http://{os.environ['PYHSS_IP']}:8080"
# The address of this container: of the phones, of the Application Server and of the capture.
RUNNER_IP = os.environ["RUNNER_IP"]


class SessionCase(IntEnum):
    ORIGINATING = 0
    TERMINATING_REGISTERED = 1


class Rule(NamedTuple):
    case: SessionCase
    handling: str = CONTINUE_SERVICE_CHAIN
    server: str = AS_URI
    priority: int = 0


PROFILES = (
    ("originating", (Rule(SessionCase.ORIGINATING),)),
    ("terminating", (Rule(SessionCase.TERMINATING_REGISTERED),)),
    ("bypass", ()),
    # Only for the control: a call to it must not reach the phone while the Application Server is stopped.
    ("ending", (Rule(SessionCase.TERMINATING_REGISTERED, END_CALL),)),
    # The rule of the next service stands first, so only the priority says that ours is asked first. A priority may occur
    # only once in a profile (3GPP TS 29.228, B.2.2).
    ("chained", tuple(rule for case in SessionCase for rule in (
        Rule(case, server=DOWNSTREAM_URI, priority=2 * case + 1), Rule(case, priority=2 * case)))),
    # It has a rule for our server too, so the core decides not to ask it about a call by this subscriber.
    ("downstream-only", (
        Rule(SessionCase.ORIGINATING, server=DOWNSTREAM_URI), Rule(SessionCase.TERMINATING_REGISTERED, priority=1))),
)
# Two people who call the same room. The core asks the Application Server about the calls of both.
SPEECH_PROFILES = (
    ("user", (Rule(SessionCase.ORIGINATING),)),
    ("other", (Rule(SessionCase.ORIGINATING),)),
    ("room", ()),
)

# Answered calls: caller, callee, who hangs up, and the sides for which the core asks the Application Server.
ANSWERED_CALLS = (
    ("originating", "bypass", "caller", {"originating"}),
    ("originating", "bypass", "callee", {"originating"}),
    ("bypass", "terminating", "caller", {"terminating"}),
    ("bypass", "terminating", "callee", {"terminating"}),
    ("originating", "terminating", "caller", {"originating", "terminating"}),
)


def profile_xml(domain: str, imsi: str, number: str, rules: tuple[Rule, ...]) -> bytes:
    root = ET.Element("IMSSubscription")
    ET.SubElement(root, "PrivateID").text = f"{imsi}@{domain}"
    profile = ET.SubElement(root, "ServiceProfile")
    for identity in (f"sip:{imsi}@{domain}", f"sip:{number}@{domain}"):
        public = ET.SubElement(profile, "PublicIdentity")
        ET.SubElement(public, "BarringIndication").text = "0"
        ET.SubElement(public, "Identity").text = identity
    for rule in rules:
        criterion = ET.SubElement(profile, "InitialFilterCriteria")
        ET.SubElement(criterion, "Priority").text = str(rule.priority)
        trigger = ET.SubElement(criterion, "TriggerPoint")
        ET.SubElement(trigger, "ConditionTypeCNF").text = "1"
        for group, (tag, value) in enumerate((("Method", "INVITE"), ("SessionCase", str(rule.case.value)))):
            spt = ET.SubElement(trigger, "SPT")
            ET.SubElement(spt, "ConditionNegated").text = "0"
            ET.SubElement(spt, "Group").text = str(group)
            ET.SubElement(spt, tag).text = value
        app = ET.SubElement(criterion, "ApplicationServer")
        ET.SubElement(app, "ServerName").text = rule.server
        ET.SubElement(app, "DefaultHandling").text = rule.handling
    return ET.tostring(root, encoding="utf-8", xml_declaration=True)


def api(path, payload=None):
    data = json.dumps(payload).encode() if payload is not None else None
    request = Request(
        f"{PYHSS_API}{path}",
        data=data,
        headers={"Content-Type": "application/json"},
        method="PUT" if data is not None else "GET",
    )
    with urlopen(request, timeout=5) as response:
        return json.load(response)


def wait_for_api():
    deadline = time.monotonic() + 60
    while True:
        try:
            api("/ims_subscriber/list")
            return
        except URLError:
            if time.monotonic() >= deadline:
                raise
            time.sleep(2)


def connect_cx(host, port, codec):
    # PyHSS starts the Diameter listener and its request worker separately.
    deadline = time.monotonic() + 60
    while True:
        peer = None
        try:
            peer = socket.create_connection((host, port), timeout=max(0.1, min(deadline - time.monotonic(), 5)))
            with peer.makefile("rb") as stream:
                exchange(peer, stream, codec, codec.Request_257(), 257, 0)
            peer.settimeout(10)
            return peer
        except (ConnectionRefusedError, TimeoutError) as error:
            if peer is not None:
                peer.close()
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise TimeoutError("PyHSS did not answer the Diameter capabilities exchange") from error
            time.sleep(min(2, remaining))
        except BaseException:
            if peer is not None:
                peer.close()
            raise


def exchange(peer, stream, codec, request, command, application):
    outbound = bytes.fromhex(request)
    peer.sendall(outbound)
    try:
        header = stream.read(20)
    except TimeoutError as error:
        raise TimeoutError(f"no Diameter answer for command {command}") from error
    if len(header) != 20:
        raise RuntimeError(f"incomplete Diameter answer for command {command}")
    length = int.from_bytes(header[1:4], "big")
    if length < 20 or length > 65536:
        raise RuntimeError(f"invalid Diameter length for command {command}")
    payload = stream.read(length - 20)
    if len(payload) != length - 20:
        raise RuntimeError(f"truncated Diameter answer for command {command}")
    meta, avps = codec.decode_diameter_packet(header + payload)
    if (header[0] != 1 or header[4] & 0xA0 or header[12:20] != outbound[12:20]
            or meta["command_code"] != command or meta["ApplicationId"] != application
            or codec.get_avp_data(avps, 268) != ["000007d1"]):
        raise RuntimeError(f"unexpected Diameter answer for command {command}")
    return avps


def validate_profile(schema: ET.XMLSchema, body: bytes, label: str) -> ET._Element:
    try:
        root = ET.fromstring(body, parser=ET.XMLParser(resolve_entities=False, no_network=True))
        schema.assertValid(root)
        return root
    except (ET.XMLSyntaxError, ET.DocumentInvalid) as error:
        raise RuntimeError(f"{label} does not conform to the pinned Cx XML schema: {error}") from error


def check_profile(root: ET._Element, domain: str, imsi: str, number: str, rules: tuple[Rule, ...]):
    profiles = root.findall("ServiceProfile")
    if len(profiles) != 1 or root.findtext("PrivateID") != f"{imsi}@{domain}":
        raise RuntimeError("Cx returned the wrong subscriber profile")
    identities = [(node.findtext("Identity"), node.findtext("BarringIndication"))
                  for node in profiles[0].findall("PublicIdentity")]
    if len(identities) != 2 or set(identities) != {(f"sip:{imsi}@{domain}", "0"), (f"sip:{number}@{domain}", "0")}:
        raise RuntimeError("Cx returned different public identities or barring indications")
    criteria = profiles[0].findall("InitialFilterCriteria")
    if len(criteria) != len(rules):
        raise RuntimeError(f"Cx returned {len(criteria)} iFCs, expected {len(rules)}")
    for criterion, rule in zip(criteria, rules):
        probes = [
            (node.findtext("ConditionNegated"), node.findtext("Group"),
             node.findtext("Method"), node.findtext("SessionCase"))
            for node in criterion.findall("TriggerPoint/SPT")
        ]
        if (criterion.findtext("Priority") != str(rule.priority)
                or criterion.findtext("TriggerPoint/ConditionTypeCNF") != "1"
                or probes != [("0", "0", "INVITE", None), ("0", "1", None, str(rule.case.value))]
                or criterion.findtext("ApplicationServer/ServerName") != rule.server
                or criterion.findtext("ApplicationServer/DefaultHandling") != rule.handling):
            raise RuntimeError("Cx returned different trigger criteria or service handling")


def verify_registration(run: Path, domain: str, name: str, imsi: str, number: str, through_pcscf: bool, port: int = 5092,
                        expires: int = 300):
    # Public Milenage test set 1. These values belong to the disposable lab.
    key = "465b5ce8b199b49faa5f0a2ee238a6bc"
    operator = "cdc202d5123e20f62b6d676ac72cb318"
    operator_variant = "cd63cb71954a9f4e48a5994e37a02baf"
    apn = api("/apn/", {"apn": "robotelos-ims-lab", "apn_ambr_dl": 1000000, "apn_ambr_ul": 1000000})
    auc = api("/auc/", {"imsi": imsi, "ki": key, "opc": operator_variant, "amf": "8000", "sqn": 0})
    api("/subscriber/", {
        "imsi": imsi, "msisdn": number, "enabled": True,
        "auc_id": auc["auc_id"], "default_apn": apn["apn_id"], "apn_list": str(apn["apn_id"]),
    })

    private_id = f"{imsi}@{domain}"
    credentials = f"[authentication username={private_id} aka_K=0x{key} aka_OP=0x{operator}]"
    data = Path("/tmp/robotelos-register.csv")
    data.write_text(f"SEQUENTIAL\n{imsi};{domain};{credentials}\n", encoding="ascii")
    trace, messages = proof.trace_files(run, f"register-{name}")
    if through_pcscf:
        destination = f"{os.environ['PCSCF_IP']}:5060"
        visited_header = ""
    else:
        destination = f"{os.environ['ICSCF_IP']}:4060"
        visited_header = f'\r\nP-Visited-Network-ID: "{domain}"'
    result = subprocess.run([
        "sipp", destination, "-sf", str(SCRIPTS / "test-ims-register.xml"),
        "-key", "lab_visited_header", visited_header,
        "-key", "lab_expires", str(expires),
        "-inf", str(data), "-i", RUNNER_IP, "-p", str(port),
        "-trace_msg", "-message_file", str(messages),
        "-m", "1", "-nostdin", "-timeout", "45", "-timeout_error",
        "-trace_err", "-error_file", str(trace),
    ], timeout=55, check=False)
    if result.returncode:
        if trace.is_file():
            print(trace.read_text(encoding="utf-8", errors="replace"), file=sys.stderr)
        result.check_returncode()

    subscriber = api(f"/ims_subscriber/ims_subscriber_imsi/{imsi}")
    expected_scscf = f"sip:scscf.{domain}:6060"
    if subscriber.get("scscf") != expected_scscf or not subscriber.get("scscf_timestamp"):
        raise RuntimeError(f"PyHSS did not record the registration at {expected_scscf}")
    entry = "P-CSCF" if through_pcscf else "I-CSCF"
    print(f"SIP REGISTER via {entry} verified: AKAv1-MD5, 200 OK, and HSS serving S-CSCF", flush=True)
    service_routes = re.findall(r"^Service-Route:\s*([^\r\n]+)", messages.read_text(), re.IGNORECASE | re.MULTILINE)
    if not service_routes:
        raise RuntimeError("registered subscriber did not receive a Service-Route")
    return service_routes[-1]


class Call(NamedTuple):
    token: str  # the random start of its Call-ID
    caller: str  # the message trace of each phone
    callee: str


class PlacedCall(NamedTuple):
    token: str
    caller: subprocess.Popen
    callee: subprocess.Popen
    caller_trace: Path
    callee_trace: Path

    def read(self):
        return Call(self.token, *(file.read_text(encoding="utf-8", errors="replace") if file.exists() else ""
                                  for file in (self.caller_trace, self.callee_trace)))


@contextmanager
def placed_call(run, case, domain, caller, callee, caller_file, callee_file):
    """Starts both phones with these two scenarios. Neither runs after the block."""
    caller_id, caller_port, service_route = caller
    callee_id, callee_port, _ = callee
    target = f"{os.environ['PCSCF_IP']}:5060"
    token = secrets.token_hex(8)
    common = ["sipp", "-i", RUNNER_IP, "-m", "1",
              "-key", "from_impu", f"{caller_id}@{domain}", "-key", "to_impu", f"{callee_id}@{domain}",
              "-nostdin", "-timeout", "45", "-timeout_error", "-trace_err", "-trace_msg"]
    uac_errors, uac_messages = proof.trace_files(run, f"{case}-caller")
    uas_errors, uas_messages = proof.trace_files(run, f"{case}-callee")
    where = f"{RUNNER_IP}:{callee_port}"
    proof.check_port_free(tcp_listeners(RUNNER_IP, callee_port), where)
    # The pinned P-CSCF retries large SIP requests over TCP after adding its Via and routes.
    with subprocess.Popen(common + [
        "-p", str(callee_port), "-t", "t1", "-sf", str(SCENARIOS / callee_file),
        "-error_file", str(uas_errors), "-message_file", str(uas_messages),
    ]) as uas:
        try:
            proof.wait_for_listener(lambda: tcp_listeners(RUNNER_IP, callee_port), lambda: own_sockets(uas), uas.poll,
                                    where, time.monotonic, time.sleep)
            with subprocess.Popen(common + [
                target, "-p", str(caller_port), "-sf", str(SCENARIOS / caller_file),
                "-error_file", str(uac_errors), "-message_file", str(uac_messages),
                "-cid_str", f"{token}-%u@%s",
                "-key", "service_route", service_route,
            ]) as uac:
                try:
                    yield PlacedCall(token, uac, uas, uac_messages, uas_messages)
                finally:
                    if uac.poll() is None:
                        uac.kill()
        finally:
            if uas.poll() is None:
                uas.terminate()


def wait_for_phones(phones):
    """Returns what went wrong, or None when both phones completed their side of the call."""
    for name, process, limit in (("caller", phones.caller, 50), ("callee", phones.callee, 10)):
        try:
            if status := process.wait(timeout=limit):
                return f"SIPp of the {name} ended with status {status}"
        except subprocess.TimeoutExpired:
            return f"SIPp of the {name} did not end within {limit} s"
    return None


def run_isc_call(run, case, domain, caller, callee, caller_file="uac.xml", callee_file="uas.xml"):
    """Runs one call with these two scenarios. The error of a call that fails names the call."""
    with placed_call(run, case, domain, caller, callee, caller_file, callee_file) as phones:
        problem = wait_for_phones(phones)
    call = phones.read()
    if problem:
        raise proof.failed_call(case, call.token, call.caller, call.callee, problem)
    return call


def read_counters():
    try:
        with urlopen(f"http://{proof.HEALTH_ADDRESS}/metrics", timeout=5) as response:
            page = response.read().decode()
    except OSError as error:
        raise LabError(Observation.SERVER_FAILED, "the Application Server does not show its counters") from error
    return proof.parse_counters(page)


def settled_counters():
    return proof.settled(read_counters, time.monotonic, time.sleep)


@contextmanager
def counted(file):
    """Yields a list that holds the counters before and after the block, and keeps them in file."""
    before = settled_counters()
    counters, after = [before], None
    try:
        yield counters
    finally:  # they also explain a call that failed, and a server that died in it
        try:
            after = settled_counters()
            counters.append(after)
        finally:
            file.write_text(proof.describe_counters(before, after), encoding="utf-8")


def wait_for_as(server):
    deadline = time.monotonic() + 5
    while True:
        try:
            with urlopen(f"http://{proof.HEALTH_ADDRESS}/readyz", timeout=1):
                break
        except OSError as error:
            if server.poll() is not None:
                raise LabError(Observation.SERVER_FAILED,
                               f"the Application Server ended with status {server.returncode}") from error
            if time.monotonic() >= deadline:
                raise LabError(Observation.SERVER_FAILED, "the Application Server was not ready within 5 s") from error
            time.sleep(0.05)
    counters = read_counters()
    if server.poll() is not None:
        raise LabError(Observation.SERVER_FAILED, f"the Application Server ended with status {server.returncode}")
    if counters:
        raise LabError(Observation.WRONG_COUNTERS,
                       f"the Application Server counted messages before the first call: {counters}")


def stop_as(server):
    if server.poll() is not None:
        raise LabError(Observation.SERVER_FAILED,
                       f"the Application Server ended on its own with status {server.returncode}")
    server.terminate()
    try:
        status = server.wait(timeout=10)
    except subprocess.TimeoutExpired:
        raise LabError(Observation.SERVER_FAILED, "the Application Server still ran 10 s after SIGTERM") from None
    if status != 0:
        raise LabError(Observation.SERVER_FAILED, f"the Application Server ended with status {status} after SIGTERM")


@contextmanager
def started_as(settings, log):
    """Runs the product, and kills it when it still runs after the block."""
    with subprocess.Popen([str(AS_BINARY)], env=os.environ | settings,
                          stdout=log, stderr=subprocess.STDOUT) as server:
        try:
            wait_for_as(server)
            yield server
        finally:
            if server.poll() is None:
                server.kill()


@contextmanager
def running_as(settings, log):
    """Runs the product. A block that ends without an error stops it with SIGTERM and needs exit status 0."""
    with started_as(settings, log) as server:
        yield
        stop_as(server)


@contextmanager
def paused_as(settings, log):
    """Runs the product and stops it with SIGSTOP. Its port stays open, so to the core it looks overloaded.

    It is never resumed: it would then pass on an old INVITE late. Its queue of datagrams dies with it.
    """
    def state():
        return proof.process_state(Path(f"/proc/{server.pid}/stat").read_text(encoding="utf-8"))

    with started_as(settings, log) as server:
        server.send_signal(signal.SIGSTOP)
        proof.wait_until(lambda: state().state == "T", "the Application Server was not paused", time.monotonic, time.sleep, 5)
        paused = state()
        yield
        proof.check_still_paused(paused, state())


class Capture:
    """Records the UDP datagrams to one port that reach this container, also when no process listens there.

    It keeps them in file, also when the block fails.
    """

    def __init__(self, port, file):
        self.port = port
        self.file = file
        self.datagrams = []
        self.error = None
        self.stopping = threading.Event()
        self.thread = threading.Thread(target=self.read)
        # With SOCK_DGRAM a packet starts at its IP header. Opening it needs CAP_NET_RAW.
        self.socket = socket.socket(socket.AF_PACKET, socket.SOCK_DGRAM, socket.htons(0x0800))  # ETH_P_IP
        self.socket.settimeout(0.2)

    def read(self):
        while not self.stopping.is_set():
            try:
                datagram = proof.read_udp(self.socket.recv(65535), self.port)
            except TimeoutError:
                continue
            except Exception as error:
                self.error = error
                return
            if datagram is not None:
                self.datagrams.append(datagram)

    def __enter__(self):
        self.thread.start()
        return self

    def __exit__(self, kind, _value, _traceback):
        self.stopping.set()
        self.thread.join()
        self.socket.close()
        self.file.write_text("".join(map(proof.datagram_text, self.datagrams)), encoding="utf-8")
        if self.error is not None and kind is None:
            raise LabError(Observation.PROOF_MISSING, "the capture failed") from self.error


def program_sha256():
    return hashlib.sha256(AS_BINARY.read_bytes()).hexdigest()


def verify_isc(run, domain, subscribers, result):
    print(f"Application Server under test: SHA-256 {program_sha256()}", flush=True)
    registered = {}
    for port, (name, _, imsi, number) in enumerate(subscribers, start=5092):
        # Nobody registers again, so it asks for an hour. The core grants 3240 s, more than the proof takes.
        route = verify_registration(run, domain, name, imsi, number, True, port, expires=3600)
        registered[name] = (imsi, port, route)
    with (run / "robotelos-ims-as.log").open("w", encoding="utf-8") as log:
        with result.block():
            unchained = verify_running_as(run, domain, registered, log, result)
        # The control at the end of this block belongs to the six cases of a failing server.
        with result.block():
            with result.case("call-as-stopped-originating"):
                verify_stopped_as(run, domain, registered)
            with result.case("call-as-refusing-originating"):
                verify_refusing_as(run, domain, registered, log)
            with result.block(), running_as(proof.as_settings(AS_URI, RUNNER_IP, os.environ["SCSCF_IP"], domain), log):
                for caller, callee, ends, directions in ANSWERED_CALLS:
                    side = "both-subscribers" if len(directions) > 1 else min(directions)
                    with result.case(f"call-answered-{side}-{ends}-hangs-up"):
                        verify_answered_call(run, domain, registered, caller, callee, ends, directions)
                with result.case("call-cancelled-while-ringing"):
                    verify_cancelled_call(run, domain, registered)
                with result.case("call-callee-answers-503"):
                    record_server_error(run, domain, registered)
            verify_failing_as(run, domain, registered, log, result)
            verify_control(run, domain, registered)
        with result.case("call-as-restarted-while-ringing"):
            record_restart(run, domain, registered, log)
        with result.block():
            verify_chain(run, domain, registered, log, unchained, result)


def prepare_speech(run, domain, subscribers):
    """Registers both phones and the room, and writes what the services of the spoken call read."""
    registered = {}
    for port, (name, _, imsi, number) in enumerate(subscribers, start=5092):
        # Nobody registers again, so it asks for an hour. The core grants 3240 s.
        registered[name] = (imsi, port, verify_registration(run, domain, name, imsi, number, True, port, expires=3600))
    speech.SpokenCall(
        domain=domain, runner_ip=RUNNER_IP, pcscf_ip=os.environ["PCSCF_IP"], run=str(run), registered=registered,
        as_settings=proof.as_settings(AS_URI, RUNNER_IP, os.environ["SCSCF_IP"], domain),
        password=secrets.token_hex(32),
    ).write(Path(speech.DIRECTORY))
    print("The spoken call is prepared: both phones and the room are registered", flush=True)


def verify_call(run, case, domain, registered, caller, callee, through, wrong_host=None):
    """Runs one call and checks its way to the callee."""
    call = run_isc_call(run, case, domain, registered[caller], registered[callee])
    as_host, as_port = proof.as_address(AS_URI)
    hosts = (as_host,) if wrong_host is None else (as_host, wrong_host)
    proof.check_callee(call.callee, call.token, hosts, as_port, through)
    proof.check_rings_once(call.callee, call.token, as_host, as_port, 1 if through else 0)
    return call


def verify_running_as(run, domain, registered, log, result):
    """Returns the two calls that passed the server, for the control of the chain."""
    calls = []
    with running_as(proof.as_settings(AS_URI, RUNNER_IP, os.environ["SCSCF_IP"], domain), log):
        for caller, callee, direction in (
            ("originating", "bypass", "originating"),
            ("bypass", "terminating", "terminating"),
        ):
            case = f"as-running-{direction}"
            with result.case(f"call-busy-{direction}"):
                with counted(run / f"{case}-counters.txt") as counters:
                    calls.append(verify_call(run, case, domain, registered, caller, callee, through=True))
                proof.check_passed(*counters, direction)
            print(f"iFC signaling verified: {caller} to {callee} passed the Application Server", flush=True)
        with result.case("call-busy-no-rule"):
            with counted(run / "no-rule-counters.txt") as counters:
                verify_call(run, "no-rule", domain, registered, "terminating", "bypass", through=False)
            proof.check_not_asked(*counters)
        print("iFC signaling verified: terminating to bypass did not reach the Application Server", flush=True)
    return calls


def verify_stopped_as(run, domain, registered):
    _, as_port = proof.as_address(AS_URI)
    with Capture(as_port, run / "as-stopped-capture.txt") as capture:
        call = verify_call(run, "as-stopped", domain, registered, "originating", "bypass", through=False)
    proof.check_captured(capture.datagrams, call.token, os.environ["SCSCF_IP"], RUNNER_IP)
    print("DefaultHandling verified: the core asked the stopped Application Server, and the callee was reached", flush=True)


def verify_refusing_as(run, domain, registered, log):
    # Under another name the product refuses every route and answers 500.
    wrong_host = "wrong.invalid"
    settings = proof.as_settings(AS_URI, RUNNER_IP, os.environ["SCSCF_IP"], domain, host=wrong_host)
    with running_as(settings, log):
        with counted(run / "as-refusing-counters.txt") as counters:
            verify_call(run, "as-refusing", domain, registered, "originating", "bypass", through=False, wrong_host=wrong_host)
        proof.check_refused(*counters, "originating")
        print("DefaultHandling verified: the Application Server answered 500, and the callee was reached", flush=True)


def verify_failing_as(run, domain, registered, log, result):
    """The cases of a failing server that the two functions above leave out: calls to a subscriber, and a paused server."""
    scscf_ip = os.environ["SCSCF_IP"]
    _, as_port = proof.as_address(AS_URI)
    wrong_host = "wrong.invalid"
    with (result.case("call-as-refusing-terminating"),
          running_as(proof.as_settings(AS_URI, RUNNER_IP, scscf_ip, domain, host=wrong_host), log)):
        with counted(run / "as-refusing-terminating-counters.txt") as counters:
            verify_call(run, "as-refusing-terminating", domain, registered, "bypass", "terminating", through=False,
                        wrong_host=wrong_host)
        proof.check_refused(*counters, "terminating")
    print("DefaultHandling verified: the Application Server answered 500 to a call to the subscriber, "
          "and the callee was reached", flush=True)

    def verify_asked(case, caller, callee):
        # A stopped or paused server counts nothing, so only the capture shows that the core asked it.
        with Capture(as_port, run / f"{case}-capture.txt") as capture:
            call = verify_call(run, case, domain, registered, caller, callee, through=False)
        proof.check_captured(capture.datagrams, call.token, scscf_ip, RUNNER_IP)

    with result.case("call-as-stopped-terminating"):
        verify_asked("as-stopped-terminating", "bypass", "terminating")
    print("DefaultHandling verified: the core asked the stopped Application Server about a call to the subscriber, "
          "and the callee was reached", flush=True)
    for direction, caller, callee, side in (("originating", "originating", "bypass", "by"),
                                            ("terminating", "bypass", "terminating", "to")):
        with (result.case(f"call-as-paused-{direction}"),
              paused_as(proof.as_settings(AS_URI, RUNNER_IP, scscf_ip, domain), log)):
            verify_asked(f"as-paused-{direction}", caller, callee)
        print(f"DefaultHandling verified: the core asked the paused Application Server about a call {side} the subscriber, "
              "and the callee was reached", flush=True)


def verify_control(run, domain, registered):
    """The rule of this subscriber ends the call when the server fails. So the check of the cases above must fail here."""
    _, as_port = proof.as_address(AS_URI)
    case = "as-stopped-ending"
    with Capture(as_port, run / f"{case}-capture.txt") as capture:
        try:
            verify_call(run, case, domain, registered, "bypass", "ending", through=False)
        except proof.PhoneNotReached as error:
            found = error
        else:
            raise RuntimeError(f"the control {case} failed: the phone was reached, but its rule ends the call")
    proof.check_ended_by_rule(found)
    proof.check_captured(capture.datagrams, found.token, os.environ["SCSCF_IP"], RUNNER_IP)
    print(f"Control verified: with a rule that ends the call, the check fails: {found}", flush=True)


def verify_answered_call(run, domain, registered, caller, callee, ends, directions):
    """One phone answers, and one of them hangs up (ends). The server may take part only in the setup."""
    case = f"answered-{caller}-to-{callee}-{ends}-ends"
    scenarios = {side: f"{phone}-answered-{'ends' if side == ends else 'waits'}.xml"
                 for side, phone in (("caller", "uac"), ("callee", "uas"))}
    with counted(run / f"{case}-counters.txt") as counters:
        call = run_isc_call(run, case, domain, registered[caller], registered[callee],
                            scenarios["caller"], scenarios["callee"])
    proof.check_setup_only(*counters, directions)
    address = proof.as_address(AS_URI)
    proof.check_rings_once(call.callee, call.token, *address, len(directions))
    proof.check_direct(call.callee, call.token, "ACK", *address)
    proof.check_direct(call.callee if ends == "caller" else call.caller, call.token, "BYE", *address)
    print(f"Answered call verified: {caller} to {callee}, the {ends} hung up, and the Application Server saw only the setup",
          flush=True)


def verify_cancelled_call(run, domain, registered):
    with counted(run / "cancelled-counters.txt") as counters:
        call = run_isc_call(run, "cancelled", domain, registered["originating"], registered["bypass"],
                            "uac-cancel.xml", "uas-cancel.xml")
    proof.check_cancelled(*counters, "originating")
    proof.check_rings_once(call.callee, call.token, *proof.as_address(AS_URI), 1)
    proof.check_stopped_ringing(call.callee, call.token)
    print("Cancelled call verified: originating to bypass stopped ringing, and the caller received 487", flush=True)


def record_server_error(run, domain, registered):
    """The callee answers 503. What follows is the work of the core and not of our server, so the result is neither passed nor failed."""
    with counted(run / "callee-503-counters.txt") as counters:
        call = run_isc_call(run, "callee-503", domain, registered["originating"], registered["bypass"],
                            "uac-5xx.xml", "uas-5xx.xml")
    what = proof.describe_server_error(call.callee, call.caller, call.token, *proof.as_address(AS_URI))
    counted_messages = ", ".join(sorted(map(" ".join, proof.risen(*counters))))
    print(f"OPEN, neither passed nor failed: a callee that answers 503: {what}. "
          f"The Application Server counted: {counted_messages}", flush=True)


def record_restart(run, domain, registered, log):
    """The server is killed and started again while the phone rings. What the core makes of it is recorded and not judged."""
    settings = proof.as_settings(AS_URI, RUNNER_IP, os.environ["SCSCF_IP"], domain)
    with started_as(settings, log) as first:
        with placed_call(run, "as-restarted", domain, registered["originating"], registered["bypass"],
                         "uac-late-answer.xml", "uas-late-answer.xml") as phones:
            proof.wait_until(lambda: proof.is_ringing(*phones.read()[1:], phones.token),
                             f"the call as-restarted (Call-ID {phones.token}-1) did not ring", time.monotonic, time.sleep, 10)
            first_counters = settled_counters()
            killed = datetime.now()
            first.kill()
            first.wait()
            with started_as(settings, log) as second:
                ready = datetime.now()
                problem = wait_for_phones(phones)
                second_counters = settled_counters()
                stop_as(second)
    (run / "as-restarted-counters.txt").write_text(
        f"The first process:\n{proof.describe_counters({}, first_counters)}"
        f"The second process:\n{proof.describe_counters({}, second_counters)}", encoding="utf-8")
    restart = proof.Restart(first.pid, second.pid, first_counters, second_counters, killed, ready)
    call = phones.read()
    try:
        what = proof.describe_restart(restart, call.caller, call.callee, call.token)
    except LabError as error:
        raise LabError(error.observation, f"the call as-restarted (Call-ID {call.token}-1): {error}"
                                          f"{f'. {problem}' if problem else ''}") from None
    print(f"OPEN, neither passed nor failed: the Application Server restarts while the phone rings: {what}"
          f"{f'. {problem}' if problem else ''}", flush=True)


def verify_chain(run, domain, registered, log, unchained, result):
    """The service after ours in the filter rules still gets the call. unchained are calls without such a rule, for the control."""
    servers = proof.as_address(AS_URI), proof.as_address(DOWNSTREAM_URI)
    chained = []
    with running_as(proof.as_settings(AS_URI, RUNNER_IP, os.environ["SCSCF_IP"], domain), log):
        for caller, callee, direction in (("chained", "bypass", "originating"), ("bypass", "chained", "terminating")):
            case = f"chained-{direction}"
            with result.case(f"call-next-service-{direction}"):
                with counted(run / f"{case}-counters.txt") as counters:
                    call = verify_call(run, case, domain, registered, caller, callee, through=True)
                proof.check_passed(*counters, direction)
                proof.check_chain(call.callee, call.token, *servers, through_ours=True)
            chained.append(call)
            print(f"Service chain verified: {caller} to {callee} passed the Application Server and then the next service",
                  flush=True)
            print(f"Recorded, not judged: the INVITE of {caller} to {callee} reached the phone with "
                  f"{proof.describe_chain(call.callee, call.token)}", flush=True)
        with result.case("call-next-service-only"):
            with counted(run / "downstream-only-counters.txt") as counters:
                call = verify_call(run, "downstream-only", domain, registered, "downstream-only", "bypass", through=False)
            proof.check_not_asked(*counters)
            proof.check_chain(call.callee, call.token, *servers, through_ours=False)
        print("Service chain verified: downstream-only to bypass passed the next service without the Application Server",
              flush=True)
    controls = [(call, True, "the next service did not get the call") for call in unchained]
    controls.append((chained[0], False, "passed our Application Server 1 times, expected 0"))
    for call, through_ours, problem in controls:
        found = proof.check_fails(problem, proof.check_chain, call.callee, call.token, *servers, through_ours)
        print(f"Control verified: the check of the chain fails for the call with the Call-ID {call.token}-1: {found}", flush=True)


def tcp_listeners(host, port):
    return proof.listener_inodes(Path("/proc/net/tcp").read_text(encoding="ascii"),
                                 Path("/proc/net/tcp6").read_text(encoding="ascii"), host, port)


def own_sockets(process):
    links = []
    try:
        for descriptor in Path(f"/proc/{process.pid}/fd").iterdir():
            with suppress(FileNotFoundError):  # closed meanwhile
                links.append(os.readlink(descriptor))
    except FileNotFoundError:  # the process has ended
        pass
    return proof.socket_inodes(links)


class QuietLog:
    def log(self, **_fields):
        pass


def main():
    # The image of the runner contains the pinned PyHSS, only for its Diameter codec.
    sys.path.insert(0, "/pyhss/lib")
    from diameter import Diameter

    mcc = os.environ["MCC"]
    mnc = os.environ["MNC"]
    if not (mcc.isascii() and mcc.isdigit() and len(mcc) == 3
            and mnc.isascii() and mnc.isdigit() and len(mnc) in (2, 3)):
        raise RuntimeError("invalid test PLMN")
    domain = f"ims.mnc{mnc.zfill(3)}.mcc{mcc}.3gppnetwork.org"
    schema_file, run, mode = sys.argv[1:]
    run = Path(run)
    if mode == "isc":  # before anything that can fail or that uses up the fresh lab
        result = lab_result.start(run, os.environ.get("ROBOTELOS_COMMIT"), program_sha256())
        print(result.describe(), flush=True)
    schema = ET.XMLSchema(file=schema_file)
    wait_for_api()
    proof.check_fresh(api("/ims_subscriber/list"))
    subscribers = []
    for index, (name, rules) in enumerate(SPEECH_PROFILES if mode == "speech" else PROFILES, start=1):
        imsi = mcc + mnc + str(index).zfill(15 - len(mcc) - len(mnc))
        number = f"555010{index}"
        template = f"ifc/{name}.xml"  # PyHSS reads the same volume below its own directory
        body = profile_xml(domain, imsi, number, rules)
        validate_profile(schema, body, f"outbound {name} profile")
        (Path("/pyhss") / template).write_bytes(body)
        api("/ims_subscriber/", {"imsi": imsi, "msisdn": number, "ifc_path": template})
        subscribers.append((name, rules, imsi, number))

    origin = f"testclient.hss.{domain}"
    codec = Diameter(QuietLog(), originHost=origin, originRealm=domain, mcc=mcc, mnc=mnc.zfill(3))
    with connect_cx(os.environ["PYHSS_IP"], int(os.environ["PYHSS_BIND_PORT"]), codec) as peer:
        with peer.makefile("rb") as stream:
            for name, rules, imsi, number in subscribers:
                # Server-Assignment-Type 0 requests data without registration.
                answer = exchange(peer, stream, codec, codec.Request_16777216_301(imsi, domain, 0), 301, 16777216)
                user_data = codec.get_avp_data(answer, 606)
                if len(user_data) != 1:
                    raise RuntimeError(f"Cx did not return one User-Data AVP for {name}")
                root = validate_profile(schema, bytes.fromhex(user_data[0]), f"returned {name} profile")
                check_profile(root, domain, imsi, number, rules)
                print(f"Cx profile verified: {name}", flush=True)

    if mode == "isc":
        verify_isc(run, domain, subscribers, result)
        print(result.describe(), flush=True)
    elif mode == "speech":
        prepare_speech(run, domain, subscribers)
    elif mode in ("register", "access"):
        name, _, imsi, number = subscribers[0]
        verify_registration(run, domain, name, imsi, number, through_pcscf=mode == "access")


if __name__ == "__main__":
    main()
