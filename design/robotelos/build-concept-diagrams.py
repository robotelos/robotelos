#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
"""Writes robotelos-goals.svg, robotelos-sync.svg and robotelos-reconnect.svg, three README diagrams.

Run from the repository root:
    python3 design/robotelos/build-concept-diagrams.py
"""
import pathlib
import sys

HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from diagram_kit import ACC, DIM, MUTE, Canvas  # noqa: E402

SCRIPT = "build-concept-diagrams.py"


def goals():
    c = Canvas(
        960, 430, "rg", "From a message to running steps",
        "A person's message reaches the goal manager, which keeps the goal and its constraints. The task planner turns the goal into steps; "
        "a language model proposes the plan and code validates it. The behavior tree runs the steps as operations and switches to a planned fallback when a step is blocked.",
    )
    c.box(24, 150, 130, 100, "Person", "writes a message", sub2="approves actions")
    c.box(194, 130, 170, 140, "Goal manager", "what should be true", accent=True, sub2="goals · constraints")
    c.box(404, 130, 170, 140, "Task planner", "the steps, in order", accent=True, sub2="skills chosen")
    c.box(614, 130, 170, 140, "Behavior tree", "runs the steps", accent=True, sub2="reacts to change")
    c.box(824, 150, 112, 100, "Operations", "single actions")
    c.tag(279, 256, "MISSION CONTROL", "middle", DIM)
    c.tag(489, 256, "ROUTE PLANNER", "middle", DIM)
    c.tag(699, 256, "CONTROL LOOP", "middle", DIM)
    c.arrow("M154,200 L194,200", "k")
    c.arrow("M364,200 L404,200", "k")
    c.arrow("M574,200 L614,200", "k")
    c.arrow("M784,200 L824,200", "k")
    c.tag(384, 192, "goal", "middle", ACC)
    c.tag(594, 192, "plan", "middle", ACC)
    c.box(404, 24, 170, 56, "Language model", "proposes a plan", dash=True)
    c.arrow("M489,80 L489,130", "a", dash=True)
    c.tag(499, 108, "code validates", "start", MUTE)
    c.arrow("M699,270 L699,330 L489,330 L489,270", "c", dash=True)
    c.tag(594, 322, "blocked step: planned fallback", "middle", ACC)
    c.tag(480, 380, "The model proposes. Code decides what runs, and in which order.", "middle", MUTE)
    c.tag(480, 398, "Every action that changes something still needs the person's approval.", "middle", DIM)
    c.write(HERE / "robotelos-goals.svg", SCRIPT)


def sync():
    c = Canvas(
        960, 500, "rs", "One conversation, many clients",
        "A phone sends a command to the gateway. The gateway appends events to the journal and returns a receipt. "
        "Every client follows the same ordered stream: the phone and laptop render an approval as a generative UI surface, the terminal shows its text fallback.",
    )
    for y, name, sub, sub2 in [
        (40, "Phone", "sends a command", "answers the approval"),
        (190, "Laptop", "renders the surface", "follows the same stream"),
        (340, "Terminal", "shows the text", "fallback"),
    ]:
        c.box(24, y, 200, 84, name, sub, sub2=sub2)
    c.frame(300, 20, 360, 440, "SERVER")
    c.box(330, 44, 300, 76, "Gateway", "validates · receipts · fan-out")
    c.box(330, 190, 300, 240, "Journal", "the only source of truth", accent=True, top=True)
    for y, label in [(236, "message"), (284, "approval obligation"), (332, "surface (A2UI)")]:
        c.box(360, y, 240, 38, label, tsize=12)
    c.arrow("M224,70 L330,70")
    c.tag(277, 62, "command", "middle", MUTE)
    c.arrow("M480,120 L480,190", "k")
    c.tag(490, 160, "append", "start", ACC)
    c.arrow("M330,320 L277,320 L277,106 L224,106", "k")
    c.arrow("M277,232 L224,232", "k")
    c.arrow("M277,320 L277,382 L224,382", "k")
    c.tag(268, 300, "events", "end", ACC)
    c.box(736, 40, 200, 84, "Agent", "a participant too", sub2="asks for approval")
    c.arrow("M736,82 L630,82")
    c.box(736, 190, 200, 84, "Cursor", "each client keeps one", sub2="resume after offline")
    c.box(736, 330, 200, 100, "Generative UI", "A2UI v1.0 surface", accent=True, sub2="plus a text fallback")
    c.arrow("M600,351 L736,351", "c", dash=True)
    c.tag(480, 488, "Retry a command with the same ID and it applies once.", "middle", DIM)
    c.write(HERE / "robotelos-sync.svg", SCRIPT)


def reconnect():
    c = Canvas(
        960, 470, "rr", "How a client catches up after it reconnects",
        "The journal holds positions 45 to 53. A laptop applied up to 47 and went offline. When it reconnects it subscribes from cursor 47. "
        "If the cursor is still in the journal, the server sends frames 48 to 53, marks the client as up to date, and live frames continue. "
        "If the log was trimmed, the server sends resnapshot_required, the client discards its view, subscribes without a cursor, and receives a snapshot at 53 followed by live frames.",
    )
    c.tag(40, 34, "APPLIED BEFORE GOING OFFLINE", "start", DIM)
    c.tag(40 + 3 * 76, 34, "MISSED WHILE OFFLINE", "start", ACC)
    for i, n in enumerate(range(45, 54)):
        c.box(40 + i * 76, 44, 68, 40, str(n), accent=n > 47, tsize=13)
    c.tag(40 + 2 * 76 + 34, 104, "cursor 47", "middle", MUTE)
    c.box(744, 36, 192, 56, "Laptop reconnects", "it only has its cursor")
    c.frame(24, 126, 912, 140, "THE CURSOR IS STILL IN THE JOURNAL")
    c.frame(24, 286, 912, 140, "THE CURSOR IS TOO OLD · THE LOG WAS TRIMMED")
    xs = [40, 270, 500, 730]
    row_a = [("Subscribe", "from cursor 47", False), ("Server sends", "frames 48 to 53", False), ("up_to_date", "the client has caught up", False), ("Live", "frames as they happen", True)]
    row_b = [("Subscribe", "from cursor 47", False), ("resnapshot_required", "cursor expired", False), ("Discard the view", "then subscribe fresh", False), ("Snapshot at 53", "then live frames", True)]
    for y, row in [(168, row_a), (328, row_b)]:
        for x, (t, sub, acc) in zip(xs, row):
            c.box(x, y, 190, 72, t, sub, accent=acc)
        for x in xs[:3]:
            c.arrow(f"M{x + 190},{y + 36} L{x + 230},{y + 36}", "k")
    c.tag(480, 452, "Every frame carries its own cursor, so no position is skipped or applied twice.", "middle", MUTE)
    c.write(HERE / "robotelos-reconnect.svg", SCRIPT)


goals()
sync()
reconnect()
