# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

"""Provision synthetic iFCs and read them back over Cx in the pinned PyHSS lab."""

from enum import IntEnum
import json
import os
from pathlib import Path
import socket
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


if __name__ == "__main__":
    main()
