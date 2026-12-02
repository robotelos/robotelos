#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
"""Writes the README diagrams next to this script:

    robotelos-fleet.svg      deployment: how the Control Plane runs a fleet of runtimes
    robotelos-goals.svg      flow: message, goal, plan, running tree
    robotelos-sync.svg       architecture: one conversation, many clients
    robotelos-reconnect.svg  sequence: a client catches up after it reconnects

Drawn after the grammar of diagram-design (see diagram_kit.py). Run from the repository root:
    python3 design/robotelos/build-readme-diagrams.py
(robotelos-layers.svg is the website hero and is not generated here.)
"""
import pathlib
import sys

HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from diagram_kit import Canvas  # noqa: E402

SCRIPT = "build-readme-diagrams.py"


def fleet():
    c = Canvas(
        816, 460, "fleet", "How the Control Plane runs a fleet of runtimes",
        "A console records a deployment in the Control Plane. In each cluster a fleet agent pulls it, applies it to the cluster's data database "
        "and projects a runtime pool. The operator runs the pool, and its runtimes read only from the data database. The agent reports back.",
    )
    c.zone(232, 40, 560, 260, "CLUSTER ROBOTELOS-NONPROD · DEV, STG")
    c.zone(232, 332, 560, 76, "CLUSTER ROBOTELOS-PROD · PROD", dash=True)
    c.arrow([(88, 80), (88, 108)])
    c.arrow([(256, 156), (160, 156)])
    c.arrow([(332, 188), (332, 220)])
    c.arrow([(408, 156), (504, 156)])
    c.arrow([(408, 252), (504, 252)])
    c.arrow([(232, 370), (88, 370), (88, 236)], kind="dashed")
    c.label(96, 98, "RECORD", anchor="start")
    c.label(208, 146, "PULL · REPORT")
    c.label(456, 146, "POOL INTENT")
    c.label(456, 242, "READ ONLY")
    c.label(160, 360, "PULL · REPORT")
    c.node(16, 24, 144, 56, "Console / CLI", ["deploy v3 to stg"])
    c.node(16, 108, 144, 128, "Control plane", ["PostgreSQL", "desired state", "generation"], focal=True)
    c.node(256, 124, 152, 64, "Fleet agent", ["pulls, compiles,", "applies"])
    c.node(256, 220, 152, 64, "Data database", ["releases · pointer"])
    c.node(504, 108, 256, 176, "Runtime pool", ["run by the operator", "autoscaled Deployment", "gateway + engine × N"], focal=True)
    c.note(512, 376, "the same pieces, with its own data database")
    c.note(408, 436, "Agents connect out: the control plane never connects into a cluster.")
    c.note(408, 452, "Each fleet converges on its own. A slow cluster never blocks another.", color="#98A3BD")
    c.write(HERE / "robotelos-fleet.svg", SCRIPT)


def goals():
    c = Canvas(
        816, 352, "goals", "From a message to running steps",
        "A person's message reaches the goal manager, which keeps the goal and its constraints. The task planner turns the goal into steps; "
        "a language model proposes the plan and code validates it. The behavior tree runs the steps as operations and returns a blocked step to the planner for a planned fallback.",
    )
    c.zone(156, 116, 516, 136, "GOALS TO ACTION")
    c.arrow([(128, 192), (172, 192)])
    c.arrow([(312, 192), (344, 192)])
    c.arrow([(484, 192), (516, 192)])
    c.arrow([(656, 192), (700, 192)])
    c.arrow([(414, 84), (414, 148)], kind="dashed")
    c.arrow([(586, 236), (586, 284), (414, 284), (414, 236)], kind="dashed")
    c.label(422, 110, "CODE VALIDATES", anchor="start")
    c.label(500, 274, "BLOCKED STEP")
    c.node(16, 148, 112, 88, "Person", ["writes a message", "approves actions"])
    c.node(172, 148, 140, 88, "Goal manager", ["what should be true", "mission control"])
    c.node(344, 148, 140, 88, "Task planner", ["steps, in order", "route planner"], focal=True)
    c.node(516, 148, 140, 88, "Behavior tree", ["runs the steps", "control loop"])
    c.node(700, 148, 100, 88, "Operations", ["single actions"])
    c.node(344, 24, 140, 60, "Language model", ["proposes a plan"], dash=True)
    c.note(408, 316, "The model proposes. Code decides what runs, and in which order.")
    c.note(408, 332, "Every action that changes something still needs the person's approval.", color="#98A3BD")
    c.write(HERE / "robotelos-goals.svg", SCRIPT)


def sync():
    c = Canvas(
        800, 456, "sync", "One conversation, many clients",
        "A phone sends a command to the gateway. The gateway appends events to the journal and every client follows the same ordered stream. "
        "The phone and laptop render an approval as a generative UI surface, and the terminal shows its text fallback. An agent is a participant too.",
    )
    c.zone(216, 40, 372, 372, "SERVER")
    c.arrow([(168, 96), (236, 96)])
    c.arrow([(236, 124), (168, 124)])
    c.arrow([(236, 224), (168, 224)])
    c.arrow([(236, 340), (168, 340)])
    c.arrow([(368, 282), (412, 282)])
    c.arrow([(620, 108), (368, 108)])
    c.label(202, 86, "COMMAND")
    c.label(202, 140, "EVENTS")
    c.label(202, 214, "EVENTS")
    c.label(390, 272, "APPEND")
    c.label(494, 98, "ASKS APPROVAL")
    c.node(16, 70, 152, 76, "Phone", ["renders the surface", "sends commands"])
    c.node(16, 186, 152, 76, "Laptop", ["renders the surface"])
    c.node(16, 302, 152, 76, "Terminal", ["shows the text", "fallback"])
    c.node(236, 70, 132, 308, "Gateway", ["validates", "receipts", "fan-out"])
    c.node(412, 186, 164, 192, "Journal", ["the only source of truth", "events: message,", "approval, A2UI surface"], focal=True)
    c.node(620, 70, 164, 76, "Agent", ["a participant too", "asks for approval"])
    c.note(400, 436, "Retry a command with the same ID and it applies once.", color="#98A3BD")
    c.write(HERE / "robotelos-sync.svg", SCRIPT)


def reconnect():
    c = Canvas(
        800, 532, "reconnect", "How a client catches up after it reconnects",
        "A laptop applied the journal up to position 47 and went offline. When it reconnects it subscribes from cursor 47. "
        "If the cursor is still in the journal, the server sends frames 48 to 53 and the client is up to date. If the log was trimmed, the server sends resnapshot_required, "
        "the client discards its view, subscribes without a cursor, and receives a snapshot at 53. Live frames follow in both cases.",
    )
    L, S = 260, 620
    c.lifeline(L, 76, 516)
    c.lifeline(S, 76, 516)
    c.frame(64, 136, 672, 336, "ALT", "[cursor still in the journal]", divider=292, guard2="[log trimmed: resnapshot_required]")
    c.arrow([(L, 104), (S, 104)])
    c.arrow([(S, 204), (L, 204)], kind="dashed")
    c.arrow([(S, 252), (L, 252)], accent=True)
    c.arrow([(S, 340), (L, 340)], kind="dashed")
    c.arrow([(L, 372), (300, 372), (300, 388), (L, 388)])
    c.arrow([(L, 412), (S, 412)])
    c.arrow([(S, 444), (L, 444)], kind="dashed")
    c.arrow([(S, 504), (L, 504)], kind="open")
    c.label(440, 94, "SUBSCRIBE @ 47")
    c.label(440, 194, "FRAMES 48-53")
    c.label(440, 242, "UP_TO_DATE")
    c.label(440, 330, "RESNAPSHOT")
    c.label(312, 384, "DISCARD VIEW", anchor="start")
    c.label(440, 402, "NO CURSOR")
    c.label(440, 434, "SNAPSHOT @ 53")
    c.label(440, 494, "LIVE FRAMES")
    c.node(184, 24, 152, 52, "Laptop", ["the client"])
    c.node(544, 24, 152, 52, "Server", ["gateway + journal"])
    c.note(244, 100, "applied up to 47,", anchor="end")
    c.note(244, 116, "then went offline", anchor="end")
    c.write(HERE / "robotelos-reconnect.svg", SCRIPT)


if __name__ == "__main__":
    fleet()
    goals()
    sync()
    reconnect()
