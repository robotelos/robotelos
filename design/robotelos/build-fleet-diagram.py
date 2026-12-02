#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
"""Writes design/robotelos/robotelos-fleet.svg, the README fleet diagram.

Run from the repository root:
    python3 design/robotelos/build-fleet-diagram.py
"""
import pathlib
import sys

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
from diagram_kit import ACC, DIM, MUTE, Canvas  # noqa: E402

c = Canvas(
    960, 520, "rf", "How the Control Plane runs a fleet of runtimes",
    "The Control Plane records a deployment. In each cluster a fleet agent pulls it, applies it to the fleet's data database "
    "and projects a runtime pool. The operator runs the pool of runtimes, which read only from the data database. The agent reports back.",
)


def cluster(ct, name):
    c.frame(360, ct, 580, 210, name)
    c.box(380, ct + 48, 150, 64, "Fleet agent", "pulls, compiles,", sub2="applies")
    c.box(380, ct + 140, 150, 56, "Data database", "releases · pointer")
    c.arrow(f"M455,{ct + 112} L455,{ct + 140}")
    c.frame(600, ct + 34, 324, 164, "RUNTIME POOL · DEPLOYMENT + AUTOSCALER", dash=True)
    for i in range(3):
        c.box(616 + i * 100, ct + 80, 92, 70, "Runtime", "gateway", sub2="engine")
    c.tag(762, ct + 176, "the operator creates and scales the pool")
    c.arrow(f"M530,{ct + 80} L600,{ct + 80}", "c")
    c.tag(565, ct + 70, "pool intent")
    c.arrow(f"M530,{ct + 168} L600,{ct + 168}")
    c.tag(565, ct + 158, "read only")


cluster(24, "CLUSTER ROBOTELOS-NONPROD · DEV, STG")
cluster(254, "CLUSTER ROBOTELOS-PROD · PROD")
c.box(24, 60, 230, 66, "Console / CLI", "deploy v3 to stg")
c.box(24, 190, 230, 108, "Control plane", "PostgreSQL: desired state,", accent=True, sub2="generation, fleet revision")
c.arrow("M139,126 L139,190", "k")
c.pill(139, 158, 1)
c.tag(155, 162, "record", "start", ACC)
c.arrow("M380,96 L317,96 L317,222 L254,222", "c")
c.pill(317, 160, 2)
c.arrow("M380,326 L317,326 L317,266 L254,266", "c")
c.pill(317, 296, 2)
c.tag(303, 164, "pull, then report", "end", ACC)
c.tag(303, 332, "pull, then report", "end", ACC)
c.tag(480, 486, "Agents connect out: the control plane never connects into a cluster.", "middle", MUTE)
c.tag(480, 504, "Each fleet converges on its own. A slow cluster never blocks another.", "middle", DIM)
c.write(sys.argv[1] if len(sys.argv) > 1 else pathlib.Path(__file__).with_name("robotelos-fleet.svg"), "build-fleet-diagram.py")
