# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

"""Asks the subscriber database of the IMS lab for profiles, as the core does over the Cx interface.

    robotelos_ims_lab_cx.py <XML schema of Cx> <IMS domain> <IMSI>=<file of the written profile> ...

It checks every written and every returned profile against the schema, and prints one JSON object with the returned profile of
each IMSI. The Go package ims/lab runs it in the container "runner" and compares the profiles with the filter rules. It is
Python because it uses the Diameter codec of PyHSS, which the image of the runner contains.
"""

from contextlib import redirect_stdout
import json
import os
from pathlib import Path
import socket
import sys
import time

from lxml import etree as ET

DIAMETER_SUCCESS = "000007d1"
CAPABILITIES_EXCHANGE = 257
SERVER_ASSIGNMENT = 301
CX = 16777216
RESULT_CODE = 268
USER_DATA = 606


class QuietLog:
    def log(self, **_fields):
        pass


def validate(schema, body, label):
    try:
        schema.assertValid(ET.fromstring(body, parser=ET.XMLParser(resolve_entities=False, no_network=True)))
    except (ET.XMLSyntaxError, ET.DocumentInvalid) as error:
        raise RuntimeError(f"{label} does not conform to the pinned Cx XML schema: {error}") from error


def exchange(peer, codec, request, command, application):
    """Sends one Diameter request and returns the values of its successful answer."""
    outbound = bytes.fromhex(request)
    peer.sendall(outbound)
    with peer.makefile("rb") as stream:
        header = stream.read(20)
        if len(header) != 20:
            raise RuntimeError(f"incomplete Diameter answer for command {command}")
        length = int.from_bytes(header[1:4], "big")
        if not 20 <= length <= 65536:
            raise RuntimeError(f"invalid Diameter length for command {command}")
        payload = stream.read(length - 20)
    if len(payload) != length - 20:
        raise RuntimeError(f"truncated Diameter answer for command {command}")
    meta, values = codec.decode_diameter_packet(header + payload)
    is_answer = header[0] == 1 and not header[4] & 0xA0 and header[12:20] == outbound[12:20]
    if (not is_answer or (meta["command_code"], meta["ApplicationId"]) != (command, application)
            or codec.get_avp_data(values, RESULT_CODE) != [DIAMETER_SUCCESS]):
        raise RuntimeError(f"unexpected Diameter answer for command {command}")
    return values


def connect(address, codec):
    """Returns a connection that PyHSS has accepted. PyHSS starts its listener and its worker separately, so it may take a while."""
    deadline = time.monotonic() + 60
    while True:
        try:
            peer = socket.create_connection(address, timeout=5)
            try:
                exchange(peer, codec, codec.Request_257(), CAPABILITIES_EXCHANGE, 0)
                peer.settimeout(10)
                return peer
            except BaseException:
                peer.close()
                raise
        except (ConnectionRefusedError, TimeoutError) as error:
            if time.monotonic() >= deadline:
                raise TimeoutError("PyHSS did not answer the Diameter capabilities exchange") from error
            time.sleep(2)


def ask(peer, codec, imsi, domain):
    """Returns the profile of one subscriber. Server-Assignment-Type 0 asks for the data without a registration."""
    answer = exchange(peer, codec, codec.Request_16777216_301(imsi, domain, 0), SERVER_ASSIGNMENT, CX)
    user_data = codec.get_avp_data(answer, USER_DATA)
    if len(user_data) != 1:
        raise RuntimeError(f"Cx did not return one User-Data value for the IMSI {imsi}")
    return bytes.fromhex(user_data[0])


def ask_all(subscribers, schema, domain):
    """Returns the profile of each IMSI."""
    sys.path.insert(0, "/pyhss/lib")
    from diameter import Diameter
    codec = Diameter(QuietLog(), originHost=f"testclient.hss.{domain}", originRealm=domain, mcc=os.environ["MCC"],
                     mnc=os.environ["MNC"].zfill(3))
    returned = {}
    with connect((os.environ["PYHSS_IP"], int(os.environ["PYHSS_BIND_PORT"])), codec) as peer:
        for imsi, _ in subscribers:
            profile = ask(peer, codec, imsi, domain)
            validate(schema, profile, f"the returned profile of the IMSI {imsi}")
            returned[imsi] = profile.decode()
    return returned


def main():
    schema_file, domain, *subscribers = sys.argv[1:]
    schema = ET.XMLSchema(file=schema_file)
    subscribers = [subscriber.split("=", 1) for subscriber in subscribers]
    for imsi, file in subscribers:
        validate(schema, Path(file).read_bytes(), f"the written profile of the IMSI {imsi}")
    with redirect_stdout(sys.stderr):  # PyHSS prints its database requests
        returned = ask_all(subscribers, schema, domain)
    print(json.dumps(returned))


if __name__ == "__main__":
    main()
