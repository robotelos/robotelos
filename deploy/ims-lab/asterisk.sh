#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# start: takes the configuration that the runner prepared, and runs Asterisk, the room of the spoken call.
# ready: the health check.
set -euo pipefail
case "${1:-}" in
  start)
    for name in http ari pjsip extensions; do
      install -o asterisk -g asterisk -m 0640 "/speech/asterisk/$name.conf" "/etc/asterisk/$name.conf"
    done
    exec asterisk -f -n -U asterisk -G asterisk
    ;;
  ready)
    timeout 4 asterisk -rx 'core waitfullybooted' >/dev/null
    # Asterisk also runs when it could not bind the address that the core calls. 13E6 is port 5094, 0A a listening socket.
    grep -q ':13E6 ' /proc/net/udp
    grep -Eq ':13E6 [0-9A-F]+:0000 0A ' /proc/net/tcp
    . /speech/phone.env
    # curl reads the login from its standard input, so it is in no list of processes.
    printf 'user = "%s:%s"\n' "$ROBOTELOS_PHONE_ARI_USER" "$ROBOTELOS_PHONE_ARI_PASSWORD" \
      | curl --fail --silent --max-time 3 --output /dev/null --config - "$ROBOTELOS_PHONE_ARI/asterisk/ping"
    ;;
  *) echo "usage: ims-lab-asterisk start|ready" >&2; exit 2 ;;
esac
