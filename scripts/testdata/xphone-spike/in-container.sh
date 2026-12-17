#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
# Runs in the runner container: capture the wire, run one group of spike tests, stop the capture.
# usage: in-container.sh <pcap name> <go test -run pattern>
set -uo pipefail
pcap="/out/$1"
tcpdump -i any -U -n -s 0 -w "$pcap" udp 2>/out/"$1".tcpdump.log &
capture=$!
sleep 1
/out/xphone-spike.test -test.run "$2" -test.v -test.count=1 -test.timeout=5m
status=$?
sleep 1
kill -INT "$capture"
wait "$capture"
exit "$status"
