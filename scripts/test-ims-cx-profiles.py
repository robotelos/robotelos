# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

"""Provision synthetic iFCs and read them back over Cx in the pinned PyHSS lab."""

import json
import os
from pathlib import Path
import socket
import sys
import time
from urllib.error import URLError
from urllib.request import Request, urlopen
import xml.etree.ElementTree as ET


AS_URI = "sip:robotelos-ims-as:5090"
PROFILES = (("originating", "0"), ("terminating", "1"), ("bypass", None))


def profile_xml(domain, imsi, number, case):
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
        for group, (tag, value) in enumerate((("Method", "INVITE"), ("SessionCase", case))):
            spt = ET.SubElement(trigger, "SPT")
            ET.SubElement(spt, "ConditionNegated").text = "0"
            ET.SubElement(spt, "Group").text = str(group)
            ET.SubElement(spt, tag).text = value
        app = ET.SubElement(criterion, "ApplicationServer")
        ET.SubElement(app, "ServerName").text = AS_URI
        ET.SubElement(app, "DefaultHandling").text = "0"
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


def connect_cx(host, port):
    # The upstream container starts the REST API before the Diameter listener.
    deadline = time.monotonic() + 60
    while True:
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            raise TimeoutError("PyHSS Cx listener did not become ready")
        try:
            peer = socket.create_connection((host, port), timeout=min(remaining, 5))
        except (ConnectionRefusedError, TimeoutError):
            time.sleep(min(2, remaining))
            continue
        peer.settimeout(10)
        return peer


def exchange(peer, stream, codec, request, command, application):
    outbound = bytes.fromhex(request)
    peer.sendall(outbound)
    header = stream.read(20)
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


def check_profile(body, identity, case):
    root = ET.fromstring(body)
    identities = [node.text for node in root.findall("./ServiceProfile/PublicIdentity/Identity")]
    if root.tag != "IMSSubscription" or identity not in identities:
        raise RuntimeError("Cx returned the wrong subscriber profile")
    rules = root.findall("./ServiceProfile/InitialFilterCriteria")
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
    if (rule.findtext("TriggerPoint/ConditionTypeCNF") != "1"
            or probes != [("0", "0", "INVITE", None), ("0", "1", None, case)]
            or rule.findtext("ApplicationServer/ServerName") != AS_URI
            or rule.findtext("ApplicationServer/DefaultHandling") != "0"):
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
    wait_for_api()
    subscribers = []
    for index, (name, case) in enumerate(PROFILES, start=1):
        imsi = mcc + mnc + str(index).zfill(15 - len(mcc) - len(mnc))
        number = f"555010{index}"
        template = f"robotelos-{name}.xml"
        (Path("/pyhss") / template).write_bytes(profile_xml(domain, imsi, number, case))
        api("/ims_subscriber/", {"imsi": imsi, "msisdn": number, "ifc_path": template})
        subscribers.append((name, case, imsi))

    origin = f"testclient.hss.{domain}"
    codec = Diameter(QuietLog(), originHost=origin, originRealm=domain, mcc=mcc, mnc=mnc.zfill(3))
    host = socket.gethostbyname(socket.gethostname())
    with connect_cx(host, int(os.environ["PYHSS_BIND_PORT"])) as peer:
        with peer.makefile("rb") as stream:
            exchange(peer, stream, codec, codec.Request_257(), 257, 0)
            for name, case, imsi in subscribers:
                # Server-Assignment-Type 0 requests data without registration.
                answer = exchange(peer, stream, codec, codec.Request_16777216_301(imsi, domain, 0), 301, 16777216)
                [body] = codec.get_avp_data(answer, 606)
                check_profile(bytes.fromhex(body), f"sip:{imsi}@{domain}", case)
                print(f"Cx profile verified: {name}", flush=True)


if __name__ == "__main__":
    main()
