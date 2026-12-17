#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail
ctl=unix:/var/run/kamailio/kamailio_ctl
kamcmd -s "$ctl" core.version >/dev/null
if [[ "$COMPONENT_NAME" != pcscf ]]; then
  peers=$(kamcmd -s "$ctl" cdp.list_peers)
  grep -Eq 'State:[[:space:]]+[IR]_Open' <<<"$peers"
  grep -Fq '16777216:10415' <<<"$peers"
fi
