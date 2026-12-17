#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# start: writes the configuration and then waits; the proofs run with "docker compose exec".
# ready: the health check.
set -euo pipefail
config=/pyhss/config.yaml
case "${1:-}" in
  start)
    # The Diameter codec of PyHSS reads this file when it is imported. The values are those of the upstream
    # /mnt/pyhss/pyhss_init.sh, so the file is the same as in the container "pyhss".
    domain="ims.mnc$(printf '%03d' "$((10#$MNC))").mcc${MCC}.3gppnetwork.org"
    sed -e "s|PYHSS_IP|$PYHSS_IP|g" -e "s|PYHSS_BIND_PORT|$PYHSS_BIND_PORT|g" -e "s|IMS_DOMAIN|$domain|g" \
        -e "s|OP_MCC|$MCC|g" -e "s|OP_MNC|$MNC|g" -e "s|MYSQL_IP|$MYSQL_IP|g" -e 's|INSTALL_PREFIX|/pyhss|g' \
        /mnt/pyhss/config.yaml > "$config.new"
    mv "$config.new" "$config"
    exec sleep infinity
    ;;
  ready)
    test -x /usr/local/bin/robotelos-ims-as
    # The image brings a config.yaml of its own, so its existence says nothing.
    grep -Fq "bind_ip: [\"$PYHSS_IP\"]" "$config"
    ! grep -Eq 'PYHSS_IP|PYHSS_BIND_PORT|IMS_DOMAIN|OP_MCC|OP_MNC|MYSQL_IP|INSTALL_PREFIX' "$config"
    ;;
  *) echo "usage: ims-lab-runner start|ready" >&2; exit 2 ;;
esac
