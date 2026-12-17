#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail
mode=${1:-cx}
case "$mode" in
  cx|register|access|isc) ;;
  *) echo "usage: ims-lab-test [cx|register|access|isc]" >&2; exit 2 ;;
esac
# Keep the existing proof in PyHSS's namespace: it deliberately uses loopback
# for its API, the pinned Diameter codec, local iFC files and raw SIP capture.
tests=/opt/robotelos-tests
ln -sfn "$tests/test-ims-register.xml" /tmp/robotelos-register.xml
ln -sfn "$tests/testdata/ims-lab/uac.xml" /tmp/robotelos-isc-uac.xml
ln -sfn "$tests/testdata/ims-lab/uas.xml" /tmp/robotelos-isc-uas.xml
if [[ "$mode" == isc && ! -x /tmp/robotelos-ims-as ]]; then
  echo "copy the built product AS to /tmp/robotelos-ims-as in pyhss first" >&2
  exit 1
fi
cd /pyhss/services
exec python3 -B "$tests/test-ims-cx-profiles.py" /opt/ims-lab/CxDataType_Rel7.xsd "$mode"
