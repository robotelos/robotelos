# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

"""Provisions synthetic subscribers for the xphone spike in a fresh IMS lab. Runs in the lab's container "runner".

It reuses the helpers of scripts/test-ims-cx-profiles.py and the public Milenage test set 1, as the lab proof does.
usage: ims_provision.py <count>  (prints one IMSI per line)
"""

import importlib.util
import os
import sys
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(SCRIPTS))
spec = importlib.util.spec_from_file_location("cx_profiles", SCRIPTS / "test-ims-cx-profiles.py")
cx = importlib.util.module_from_spec(spec)
spec.loader.exec_module(cx)

KEY = "465b5ce8b199b49faa5f0a2ee238a6bc"
OPC = "cd63cb71954a9f4e48a5994e37a02baf"


def main():
    count = int(sys.argv[1])
    mcc, mnc = os.environ["MCC"], os.environ["MNC"]
    domain = f"ims.mnc{mnc.zfill(3)}.mcc{mcc}.3gppnetwork.org"
    cx.wait_for_api()
    cx.proof.check_fresh(cx.api("/ims_subscriber/list"))
    apn = cx.api("/apn/", {"apn": "xphone-spike", "apn_ambr_dl": 1000000, "apn_ambr_ul": 1000000})
    for index in range(1, count + 1):
        imsi = mcc + mnc + str(index).zfill(15 - len(mcc) - len(mnc))
        number = f"555020{index}"
        template = f"ifc/xphone-{index}.xml"
        (Path("/pyhss") / template).write_bytes(cx.profile_xml(domain, imsi, number, None))
        auc = cx.api("/auc/", {"imsi": imsi, "ki": KEY, "opc": OPC, "amf": "8000", "sqn": 0})
        cx.api("/subscriber/", {"imsi": imsi, "msisdn": number, "enabled": True,
                                "auc_id": auc["auc_id"], "default_apn": apn["apn_id"], "apn_list": str(apn["apn_id"])})
        cx.api("/ims_subscriber/", {"imsi": imsi, "msisdn": number, "ifc_path": template})
        print(imsi, flush=True)


if __name__ == "__main__":
    main()
