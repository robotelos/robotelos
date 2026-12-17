# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

"""Provision synthetic iFCs in the pinned PyHSS lab, read them back over Cx, and place calls over the core.

It runs in the container "runner" of deploy/ims-lab: test-ims-cx-profiles.py <Cx schema> <directory of this run> <mode>
"""

from contextlib import contextmanager, suppress
from enum import IntEnum
import hashlib
import json
import os
import re
from pathlib import Path
import secrets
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
import robotelos_ims_lab_speech as speech


AS_URI = "sip:robotelos-ims-as:5090"
CONTINUE_SERVICE_CHAIN = "0"
AS_BINARY = Path("/usr/local/bin/robotelos-ims-as")
SCRIPTS = Path(__file__).parent
SCENARIOS = SCRIPTS / "testdata/ims-lab"
PYHSS_API = f"http://{os.environ['PYHSS_IP']}:8080"
# The address of this container: of the phones, of the Application Server and of the capture.
RUNNER_IP = os.environ["RUNNER_IP"]


class SessionCase(IntEnum):
    ORIGINATING = 0
    TERMINATING_REGISTERED = 1


PROFILES = (
    ("originating", SessionCase.ORIGINATING),
    ("terminating", SessionCase.TERMINATING_REGISTERED),
    ("bypass", None),
)
# Two people who call the same room. The core asks the Application Server about the calls of both.
SPEECH_PROFILES = (
    ("user", SessionCase.ORIGINATING),
    ("other", SessionCase.ORIGINATING),
    ("room", None),
)

# Answered calls: caller, callee, who hangs up, and the sides for which the core asks the Application Server.
ANSWERED_CALLS = (
    ("originating", "bypass", "caller", {"originating"}),
    ("originating", "bypass", "callee", {"originating"}),
    ("bypass", "terminating", "caller", {"terminating"}),
    ("bypass", "terminating", "callee", {"terminating"}),
    ("originating", "terminating", "caller", {"originating", "terminating"}),
)


def profile_xml(domain: str, imsi: str, number: str, case: SessionCase | None) -> bytes:
    root = ET.Element("IMSSubscription")
    ET.SubElement(root, "PrivateID").text = f"{imsi}@{domain}"
    profile = ET.SubElement(root, "ServiceProfile")
    for identity in (f"sip:{imsi}@{domain}", f"sip:{number}@{domain}"):
        public = ET.SubElement(profile, "PublicIdentity")
        ET.SubElement(public, "BarringIndication").text = "0"
        ET.SubElement(public, "Identity").text = identity
    if case is not None:
        criterion = ET.SubElement(profile, "InitialFilterCriteria")
        ET.SubElement(criterion, "Priority").text = "0"
        trigger = ET.SubElement(criterion, "TriggerPoint")
        ET.SubElement(trigger, "ConditionTypeCNF").text = "1"
        for group, (tag, value) in enumerate((("Method", "INVITE"), ("SessionCase", str(case.value)))):
            spt = ET.SubElement(trigger, "SPT")
            ET.SubElement(spt, "ConditionNegated").text = "0"
            ET.SubElement(spt, "Group").text = str(group)
            ET.SubElement(spt, tag).text = value
        app = ET.SubElement(criterion, "ApplicationServer")
        ET.SubElement(app, "ServerName").text = AS_URI
        ET.SubElement(app, "DefaultHandling").text = CONTINUE_SERVICE_CHAIN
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


def check_profile(root: ET._Element, domain: str, imsi: str, number: str, case: SessionCase | None):
    profiles = root.findall("ServiceProfile")
    if len(profiles) != 1 or root.findtext("PrivateID") != f"{imsi}@{domain}":
        raise RuntimeError("Cx returned the wrong subscriber profile")
    identities = [(node.findtext("Identity"), node.findtext("BarringIndication"))
                  for node in profiles[0].findall("PublicIdentity")]
    if len(identities) != 2 or set(identities) != {(f"sip:{imsi}@{domain}", "0"), (f"sip:{number}@{domain}", "0")}:
        raise RuntimeError("Cx returned different public identities or barring indications")
    rules = profiles[0].findall("InitialFilterCriteria")
    if case is None:
        if rules:
            raise RuntimeError("the bypass profile contains a trigger")
        return
    if len(rules) != 1:
        raise RuntimeError("Cx did not return exactly one iFC")
    rule = rules[0]
    probes = [
        (node.findtext("ConditionNegated"), node.findtext("Group"),
         node.findtext("Method"), node.findtext("SessionCase"))
        for node in rule.findall("TriggerPoint/SPT")
    ]
    if (rule.findtext("Priority") != "0"
            or rule.findtext("TriggerPoint/ConditionTypeCNF") != "1"
            or probes != [("0", "0", "INVITE", None), ("0", "1", None, str(case.value))]
            or rule.findtext("ApplicationServer/ServerName") != AS_URI
            or rule.findtext("ApplicationServer/DefaultHandling") != CONTINUE_SERVICE_CHAIN):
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


def run_isc_call(run, case, domain, caller, callee, caller_file="uac.xml", callee_file="uas.xml"):
    """Runs one call with these two scenarios."""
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
            subprocess.run(common + [
                target, "-p", str(caller_port), "-sf", str(SCENARIOS / caller_file),
                "-error_file", str(uac_errors), "-message_file", str(uac_messages),
                "-cid_str", f"{token}-%u@%s",
                "-key", "service_route", service_route,
            ], check=True, timeout=50)
            if uas.wait(timeout=10) != 0:
                raise RuntimeError("the callee did not complete its side of the call")
        finally:
            if uas.poll() is None:
                uas.terminate()
    return Call(token, *(file.read_text(encoding="utf-8", errors="replace") for file in (uac_messages, uas_messages)))


def read_counters():
    with urlopen(f"http://{proof.HEALTH_ADDRESS}/metrics", timeout=5) as response:
        return proof.parse_counters(response.read().decode())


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
                raise RuntimeError(f"the Application Server ended with status {server.returncode}") from error
            if time.monotonic() >= deadline:
                raise RuntimeError("the Application Server was not ready within 5 s") from error
            time.sleep(0.05)
    counters = read_counters()
    if server.poll() is not None:
        raise RuntimeError(f"the Application Server ended with status {server.returncode}")
    if counters:
        raise RuntimeError(f"the Application Server counted messages before the first call: {counters}")


def stop_as(server):
    if server.poll() is not None:
        raise RuntimeError(f"the Application Server ended on its own with status {server.returncode}")
    server.terminate()
    status = server.wait(timeout=10)
    if status != 0:
        raise RuntimeError(f"the Application Server ended with status {status} after SIGTERM")


@contextmanager
def running_as(settings, log):
    """Runs the product. A block that ends without an error stops it with SIGTERM and needs exit status 0."""
    with subprocess.Popen([str(AS_BINARY)], env=os.environ | settings,
                          stdout=log, stderr=subprocess.STDOUT) as server:
        try:
            wait_for_as(server)
            yield
            stop_as(server)
        finally:
            if server.poll() is None:
                server.kill()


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
            raise RuntimeError("the capture failed") from self.error


def verify_isc(run, domain, subscribers):
    print(f"Application Server under test: SHA-256 {hashlib.sha256(AS_BINARY.read_bytes()).hexdigest()}", flush=True)
    registered = {}
    for port, (name, _, imsi, number) in enumerate(subscribers, start=5092):
        route = verify_registration(run, domain, name, imsi, number, True, port)
        registered[name] = (imsi, port, route)
    with (run / "robotelos-ims-as.log").open("w", encoding="utf-8") as log:
        verify_running_as(run, domain, registered, log)
        verify_stopped_as(run, domain, registered)
        verify_refusing_as(run, domain, registered, log)
        with running_as(proof.as_settings(AS_URI, RUNNER_IP, os.environ["SCSCF_IP"], domain), log):
            for caller, callee, ends, directions in ANSWERED_CALLS:
                verify_answered_call(run, domain, registered, caller, callee, ends, directions)
            verify_cancelled_call(run, domain, registered)
            record_server_error(run, domain, registered)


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
    """Runs one call and checks its way to the callee. Returns the random start of its Call-ID."""
    call = run_isc_call(run, case, domain, registered[caller], registered[callee])
    as_host, as_port = proof.as_address(AS_URI)
    hosts = (as_host,) if wrong_host is None else (as_host, wrong_host)
    proof.check_callee(call.callee, call.token, hosts, as_port, through)
    return call.token


def verify_running_as(run, domain, registered, log):
    with running_as(proof.as_settings(AS_URI, RUNNER_IP, os.environ["SCSCF_IP"], domain), log):
        for caller, callee, direction in (
            ("originating", "bypass", "originating"),
            ("bypass", "terminating", "terminating"),
        ):
            case = f"as-running-{direction}"
            with counted(run / f"{case}-counters.txt") as counters:
                verify_call(run, case, domain, registered, caller, callee, through=True)
            proof.check_passed(*counters, direction)
            print(f"iFC signaling verified: {caller} to {callee} passed the Application Server", flush=True)
        with counted(run / "no-rule-counters.txt") as counters:
            verify_call(run, "no-rule", domain, registered, "terminating", "bypass", through=False)
        proof.check_not_asked(*counters)
        print("iFC signaling verified: terminating to bypass did not reach the Application Server", flush=True)


def verify_stopped_as(run, domain, registered):
    _, as_port = proof.as_address(AS_URI)
    with Capture(as_port, run / "as-stopped-capture.txt") as capture:
        token = verify_call(run, "as-stopped", domain, registered, "originating", "bypass", through=False)
    proof.check_captured(capture.datagrams, token, os.environ["SCSCF_IP"], RUNNER_IP)
    print("DefaultHandling verified: the core asked the stopped Application Server, and the callee was reached", flush=True)


def verify_refusing_as(run, domain, registered, log):
    # Under another name the product refuses every route and answers 500.
    wrong_host = "wrong.invalid"
    settings = proof.as_settings(AS_URI, RUNNER_IP, os.environ["SCSCF_IP"], domain, host=wrong_host)
    with running_as(settings, log):
        with counted(run / "as-refusing-counters.txt") as counters:
            verify_call(run, "as-refusing", domain, registered, "originating", "bypass", through=False, wrong_host=wrong_host)
        proof.check_refused(*counters)
        print("DefaultHandling verified: the Application Server answered 500, and the callee was reached", flush=True)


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
    schema = ET.XMLSchema(file=schema_file)
    wait_for_api()
    proof.check_fresh(api("/ims_subscriber/list"))
    subscribers = []
    for index, (name, case) in enumerate(SPEECH_PROFILES if mode == "speech" else PROFILES, start=1):
        imsi = mcc + mnc + str(index).zfill(15 - len(mcc) - len(mnc))
        number = f"555010{index}"
        template = f"ifc/{name}.xml"  # PyHSS reads the same volume below its own directory
        body = profile_xml(domain, imsi, number, case)
        validate_profile(schema, body, f"outbound {name} profile")
        (Path("/pyhss") / template).write_bytes(body)
        api("/ims_subscriber/", {"imsi": imsi, "msisdn": number, "ifc_path": template})
        subscribers.append((name, case, imsi, number))

    origin = f"testclient.hss.{domain}"
    codec = Diameter(QuietLog(), originHost=origin, originRealm=domain, mcc=mcc, mnc=mnc.zfill(3))
    with connect_cx(os.environ["PYHSS_IP"], int(os.environ["PYHSS_BIND_PORT"]), codec) as peer:
        with peer.makefile("rb") as stream:
            for name, case, imsi, number in subscribers:
                # Server-Assignment-Type 0 requests data without registration.
                answer = exchange(peer, stream, codec, codec.Request_16777216_301(imsi, domain, 0), 301, 16777216)
                user_data = codec.get_avp_data(answer, 606)
                if len(user_data) != 1:
                    raise RuntimeError(f"Cx did not return one User-Data AVP for {name}")
                root = validate_profile(schema, bytes.fromhex(user_data[0]), f"returned {name} profile")
                check_profile(root, domain, imsi, number, case)
                print(f"Cx profile verified: {name}", flush=True)

    if mode == "isc":
        verify_isc(run, domain, subscribers)
    elif mode == "speech":
        prepare_speech(run, domain, subscribers)
    elif mode in ("register", "access"):
        name, _, imsi, number = subscribers[0]
        verify_registration(run, domain, name, imsi, number, through_pcscf=mode == "access")


if __name__ == "__main__":
    main()
