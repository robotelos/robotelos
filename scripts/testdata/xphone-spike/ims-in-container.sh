#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
# Runs in the spike's own container on the IMS lab network: capture the wire, run one spike test.
# usage: ims-in-container.sh <capture name> <go test -run pattern>
set -uo pipefail
tcpdump -i any -U -n -s 0 -w "/out/$1.pcap" udp or tcp port 5060 2>"/out/$1.tcpdump.log" &
capture=$!
sleep 1
/out/xphone-spike.test -test.run "$2" -test.v -test.count=1
status=$?
sleep 1
kill -INT "$capture"
wait "$capture"
exit "$status"
