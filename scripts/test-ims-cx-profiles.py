# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

"""Provision synthetic iFCs and read them back over Cx in the pinned PyHSS lab."""

from enum import IntEnum
import errno
import json
import os
import re
from pathlib import Path
import socket
import subprocess
import sys
import time
from urllib.error import URLError
from urllib.request import Request, urlopen
from lxml import etree as ET


AS_URI = "sip:robotelos-ims-as:5090"
CONTINUE_SERVICE_CHAIN = "0"


class SessionCase(IntEnum):
    ORIGINATING = 0
    TERMINATING_REGISTERED = 1


PROFILES = (
    ("originating", SessionCase.ORIGINATING),
    ("terminating", SessionCase.TERMINATING_REGISTERED),
    ("bypass", None),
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
        f"http://127.0.0.1:8080{path}",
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


def verify_registration(domain: str, imsi: str, number: str, through_pcscf: bool, port: int = 5092):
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
    trace = Path("/tmp/robotelos-register-errors.log")
    messages = Path("/tmp/robotelos-register-messages.log")
    if through_pcscf:
        destination = f"{os.environ['PCSCF_IP']}:5060"
        visited_header = ""
    else:
        destination = f"{os.environ['ICSCF_IP']}:4060"
        visited_header = f'\r\nP-Visited-Network-ID: "{domain}"'
    result = subprocess.run([
        "/tmp/robotelos-sipp", destination, "-sf", "/tmp/robotelos-register.xml",
        "-key", "lab_visited_header", visited_header,
        "-inf", str(data), "-i", os.environ["PYHSS_IP"], "-p", str(port),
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


def run_isc_call(lab_ip, domain, caller, callee, label):
    caller_id, caller_port, service_route = caller
    callee_id, callee_port, _ = callee
    target = f"{os.environ['PCSCF_IP']}:5060"
    common = ["/tmp/robotelos-sipp", "-i", lab_ip, "-m", "1",
              "-nostdin", "-timeout", "45", "-timeout_error", "-trace_err"]
    uas_trace = Path("/tmp/robotelos-isc-uas-errors.log")
    uac_trace = Path("/tmp/robotelos-isc-uac-errors.log")
    uas_trace.unlink(missing_ok=True)
    uac_trace.unlink(missing_ok=True)
    # The pinned P-CSCF retries large SIP requests over TCP after adding its Via and routes.
    with subprocess.Popen(common + [
        "-p", str(callee_port), "-t", "t1", "-sf", "/tmp/robotelos-isc-uas.xml",
        "-error_file", str(uas_trace),
    ]) as uas:
        try:
            wait_for_tcp_listener(lab_ip, callee_port, uas)
            subprocess.run(common + [
                target, "-p", str(caller_port), "-sf", "/tmp/robotelos-isc-uac.xml",
                "-error_file", str(uac_trace),
                "-key", "from_impu", f"{caller_id}@{domain}",
                "-key", "to_impu", f"{callee_id}@{domain}",
                "-key", "service_route", service_route,
            ], check=True, timeout=50)
            if uas.wait(timeout=10) != 0:
                raise RuntimeError(f"{label}: callee did not complete the INVITE transaction")
        except (RuntimeError, subprocess.SubprocessError):
            for trace in (uac_trace, uas_trace):
                if trace.is_file():
                    print(trace.read_text(encoding="utf-8", errors="replace"), file=sys.stderr)
            raise
        finally:
            if uas.poll() is None:
                uas.terminate()


def verify_isc(domain, subscribers):
    lab_ip = os.environ["PYHSS_IP"]
    registered = {}
    for port, (name, _, imsi, number) in enumerate(subscribers, start=5092):
        route = verify_registration(domain, imsi, number, True, port)
        registered[name] = (imsi, port, route)

    log_path = Path("/tmp/robotelos-isc-relay.log")
    with log_path.open("w", encoding="utf-8") as relay_log, subprocess.Popen([
        "/tmp/robotelos-isc-relay", "-listen", f"{lab_ip}:5090",
        "-peer", f"{os.environ['SCSCF_IP']}:6060", "-peer-host", f"scscf.{domain}",
    ], stdout=relay_log, stderr=subprocess.STDOUT) as relay:
        try:
            deadline = time.monotonic() + 5
            while "ISC relay ready" not in log_path.read_text(encoding="utf-8"):
                if relay.poll() is not None or time.monotonic() >= deadline:
                    raise RuntimeError("ISC relay failed to start")
                time.sleep(0.05)
            for caller, callee, expected in (
                ("originating", "bypass", "orig"),
                ("bypass", "terminating", "term"),
                ("terminating", "bypass", None),
            ):
                offset = log_path.stat().st_size
                run_isc_call(lab_ip, domain, registered[caller], registered[callee], f"{caller} to {callee}")
                calls = re.findall(r"ISC INVITE returned to S-CSCF \(([^)]+)\)", log_path.read_bytes()[offset:].decode())
                if set(calls) != ({expected} if expected is not None else set()):
                    raise RuntimeError(f"{caller} to {callee}: unexpected ISC invocation cases {calls}")
                print(f"iFC signaling verified: {caller} to {callee}", flush=True)
        except (RuntimeError, subprocess.SubprocessError):
            print(log_path.read_text(encoding="utf-8", errors="replace"), file=sys.stderr)
            raise
        finally:
            relay.terminate()

    run_isc_call(lab_ip, domain, registered["originating"], registered["bypass"], "AS unavailable")
    print("DefaultHandling verified: the registered callee was reached with the AS unavailable", flush=True)

def wait_for_tcp_listener(host, port, process):
    deadline = time.monotonic() + 5
    while process.poll() is None and time.monotonic() < deadline:
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as probe:
            try:
                probe.bind((host, port))
            except OSError as error:
                if error.errno == errno.EADDRINUSE:
                    return
                raise
        time.sleep(0.05)
    raise RuntimeError("SIPp callee did not open its TCP listener")


class QuietLog:
    def log(self, **_fields):
        pass


def main():
    # The fixture runs in PyHSS's own disposable lab container and reuses
    # the exact Diameter codec bundled with the pinned PyHSS image.
    sys.path.insert(0, "/pyhss/lib")
    from diameter import Diameter

    mcc = os.environ["MCC"]
    mnc = os.environ["MNC"]
    if not (mcc.isascii() and mcc.isdigit() and len(mcc) == 3
            and mnc.isascii() and mnc.isdigit() and len(mnc) in (2, 3)):
        raise RuntimeError("invalid test PLMN")
    domain = f"ims.mnc{mnc.zfill(3)}.mcc{mcc}.3gppnetwork.org"
    schema = ET.XMLSchema(file=sys.argv[1])
    wait_for_api()
    subscribers = []
    for index, (name, case) in enumerate(PROFILES, start=1):
        imsi = mcc + mnc + str(index).zfill(15 - len(mcc) - len(mnc))
        number = f"555010{index}"
        template = f"robotelos-{name}.xml"
        body = profile_xml(domain, imsi, number, case)
        validate_profile(schema, body, f"outbound {name} profile")
        (Path("/pyhss") / template).write_bytes(body)
        api("/ims_subscriber/", {"imsi": imsi, "msisdn": number, "ifc_path": template})
        subscribers.append((name, case, imsi, number))

    origin = f"testclient.hss.{domain}"
    codec = Diameter(QuietLog(), originHost=origin, originRealm=domain, mcc=mcc, mnc=mnc.zfill(3))
    host = socket.gethostbyname(socket.gethostname())
    port = int(os.environ["PYHSS_BIND_PORT"])
    with connect_cx(host, port, codec) as peer:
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

    if sys.argv[2:] == ["isc"]:
        verify_isc(domain, subscribers)
    elif sys.argv[2:] in (["register"], ["access"]):
        _, _, imsi, number = subscribers[0]
        verify_registration(domain, imsi, number, through_pcscf=sys.argv[2] == "access")


if __name__ == "__main__":
    main()
