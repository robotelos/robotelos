# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

"""Provisions synthetic subscribers for the xphone spike in a fresh IMS lab. Runs in the lab's container "runner".

The keys are the public Milenage test set 1. The subscribers have no filter rules.
usage: ims_provision.py <count>  (prints one IMSI per line)
"""

import json
import os
from pathlib import Path
import sys
from urllib.request import Request, urlopen

KEY = "465b5ce8b199b49faa5f0a2ee238a6bc"
OPC = "cd63cb71954a9f4e48a5994e37a02baf"
PROFILE = """<?xml version="1.0" encoding="UTF-8"?>
<IMSSubscription><PrivateID>{imsi}@{domain}</PrivateID><ServiceProfile>
<PublicIdentity><BarringIndication>0</BarringIndication><Identity>sip:{imsi}@{domain}</Identity></PublicIdentity>
<PublicIdentity><BarringIndication>0</BarringIndication><Identity>sip:{number}@{domain}</Identity></PublicIdentity>
</ServiceProfile></IMSSubscription>
"""


def api(path, payload=None):
    """Asks PyHSS, or stores the payload there."""
    request = Request(f"http://{os.environ['PYHSS_IP']}:8080{path}", headers={"Content-Type": "application/json"},
                      data=json.dumps(payload).encode() if payload else None, method="PUT" if payload else "GET")
    with urlopen(request, timeout=5) as response:
        return json.load(response)


def main():
    count = int(sys.argv[1])
    mcc, mnc = os.environ["MCC"], os.environ["MNC"]
    domain = f"ims.mnc{mnc.zfill(3)}.mcc{mcc}.3gppnetwork.org"
    if api("/ims_subscriber/list") != []:
        sys.exit("this lab has subscribers already, and the spike needs a fresh one")
    apn = api("/apn/", {"apn": "xphone-spike", "apn_ambr_dl": 1000000, "apn_ambr_ul": 1000000})
    for index in range(1, count + 1):
        imsi = mcc + mnc + str(index).zfill(15 - len(mcc) - len(mnc))
        number = f"555020{index}"
        template = f"ifc/xphone-{index}.xml"
        (Path("/pyhss") / template).write_text(PROFILE.format(imsi=imsi, domain=domain, number=number), encoding="utf-8")
        auc = api("/auc/", {"imsi": imsi, "ki": KEY, "opc": OPC, "amf": "8000", "sqn": 0})
        api("/subscriber/", {"imsi": imsi, "msisdn": number, "enabled": True,
                             "auc_id": auc["auc_id"], "default_apn": apn["apn_id"], "apn_list": str(apn["apn_id"])})
        api("/ims_subscriber/", {"imsi": imsi, "msisdn": number, "ifc_path": template})
        print(imsi, flush=True)


if __name__ == "__main__":
    main()
