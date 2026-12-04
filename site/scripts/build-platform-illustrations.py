#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
"""Draws the four platform-section illustrations (dark variant) in one style:
one accent colour per section, 15px labels, small motion that stops under
prefers-reduced-motion. Run from site/: python3 scripts/build-platform-illustrations.py
The dinner story from the homepage is the running example."""
import os

OUT = os.path.join(os.path.dirname(__file__), "..", "static", "design", "illustrations")
BG, PANEL, LINE = "#0B1020", "#141B30", "#303A51"
TEXT, MUTED = "#E2E8F0", "#94A3B8"
VIOLET, TEAL, AMBER, RED, BLUE, GREEN = "#818CF8", "#2DD4BF", "#F59E0B", "#F87171", "#60A5FA", "#34D399"
FONT = "Inter, Geist, Arial, sans-serif"
W, H = 720, 440

STYLE = f"""<style>
text{{font-family:{FONT}}}
.pulse{{animation:pulse 2.4s ease-in-out infinite}}
@keyframes pulse{{0%,100%{{opacity:.35}}50%{{opacity:1}}}}
.dash{{stroke-dasharray:6 6;animation:dash 1.2s linear infinite}}
@keyframes dash{{to{{stroke-dashoffset:-12}}}}
@media (prefers-reduced-motion:reduce){{.pulse,.dash{{animation:none}}}}
</style>"""


def svg(title, desc, body, defs=""):
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {W} {H}" role="img" aria-label="{title}">'
            f'<title>{title}</title><desc>{desc}</desc>{STYLE}'
            f'<defs><radialGradient id="g" cx="50%" cy="0%" r="90%"><stop offset="0" stop-color="#1B2447"/><stop offset="1" stop-color="{BG}"/></radialGradient>'
            f'<marker id="a" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0 1 L9 5 L0 9z" fill="{MUTED}"/></marker>{defs}</defs>'
            f'<rect width="{W}" height="{H}" rx="18" fill="url(#g)"/>{body}</svg>')


def box(x, y, w, h, fill=PANEL, stroke=LINE, r=12, sw=1.5, extra=""):
    return f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="{r}" fill="{fill}" stroke="{stroke}" stroke-width="{sw}" {extra}/>'


def text(x, y, s, size=15, fill=TEXT, weight=500, anchor="middle", extra=""):
    return f'<text x="{x}" y="{y}" font-size="{size}" font-weight="{weight}" fill="{fill}" text-anchor="{anchor}" {extra}>{s}</text>'


def chip(x, y, s, color, w=None):
    w = w or 10 + 8.2 * len(s)
    return (f'<rect x="{x}" y="{y}" width="{w}" height="24" rx="12" fill="{color}" fill-opacity=".16" stroke="{color}" stroke-opacity=".6"/>'
            + text(x + w / 2, y + 16.5, s, 12, color, 600))


def line(d, color=MUTED, dash=False, arrow=True, sw=2):
    cls = ' class="dash"' if dash else ""
    m = ' marker-end="url(#a)"' if arrow else ""
    return f'<path d="{d}" fill="none" stroke="{color}" stroke-width="{sw}" stroke-linecap="round"{cls}{m}/>'


def durable():
    b = text(360, 44, "Dinner with Anna: book the table", 18, TEXT, 700)
    b += text(360, 66, "One goal, two workers, nothing booked twice", 13, MUTED)
    # lanes
    b += box(30, 92, 660, 78, r=14) + text(52, 118, "WORKER A", 11, VIOLET, 700, "start", 'letter-spacing=".1em"')
    b += box(30, 182, 660, 78, r=14) + text(52, 208, "WORKER B", 11, TEAL, 700, "start", 'letter-spacing=".1em"')
    b += box(60, 126, 190, 32, fill=VIOLET + "33", stroke=VIOLET, r=8) + text(155, 147, "Send booking · key k-17", 13)
    b += f'<g stroke="{RED}" stroke-width="3" stroke-linecap="round"><path d="M276 130 l22 22 M298 130 l-22 22"/></g>'
    b += text(287, 120, "crash", 12, RED, 600)
    b += box(330, 216, 150, 32, fill=AMBER + "26", stroke=AMBER, r=8) + text(405, 237, "Outcome: UNKNOWN", 13, AMBER, 600)
    b += line("M287 160 C287 190 330 200 330 228", RED, True)
    b += text(250, 196, "lease expires, old worker fenced", 12, MUTED, 500, "end")
    b += box(510, 216, 150, 32, fill=GREEN + "26", stroke=GREEN, r=8) + text(585, 237, "Asks, then confirms", 13, GREEN, 600)
    b += line("M480 232 H508", GREEN)
    # ledger
    b += box(30, 282, 660, 128, r=14)
    b += text(52, 308, "OPERATION LEDGER · written before it acts", 11, MUTED, 700, "start", 'letter-spacing=".1em"')
    steps = [("intent", VIOLET), ("sent", VIOLET), ("unknown", AMBER), ("checked", TEAL), ("confirmed", GREEN)]
    x0, gap = 78, 140
    for i, (s, c) in enumerate(steps):
        x = x0 + i * gap
        if i:
            b += f'<path d="M{x - gap + 14} 350 H{x - 14}" stroke="{LINE}" stroke-width="2"/>'
        b += f'<circle cx="{x}" cy="350" r="11" fill="{c}" fill-opacity=".25" stroke="{c}" stroke-width="2"' + (' class="pulse"' if s == "unknown" else "") + "/>"
        b += text(x, 384, s, 14, TEXT, 600)
    b += text(360, 402, "same key on every retry", 12, MUTED)
    return svg("Durable execution", "A worker crashes mid-booking; the outcome is recorded as unknown, a replacement asks the restaurant and confirms once.", b)


def orchestrate():
    b = text(360, 44, "From a goal to a verified outcome", 18, TEXT, 700)
    b += text(360, 66, "The model proposes. Code checks, schedules and verifies.", 13, MUTED)
    b += box(30, 100, 190, 64, fill=VIOLET + "26", stroke=VIOLET) + text(125, 128, "Goal", 11, VIOLET, 700) + text(125, 150, "Dinner with Anna", 15, TEXT, 600)
    b += line("M220 132 H258", VIOLET)
    b += box(262, 100, 190, 64) + text(357, 124, "Plan", 11, MUTED, 700) + text(357, 146, "proposed by the model", 13)
    b += chip(287, 172, "✓ checked by code", GREEN, 140)
    b += line("M452 132 H490", VIOLET)
    b += box(494, 100, 196, 64, fill=GREEN + "1f", stroke=GREEN) + text(592, 124, "Outcome", 11, GREEN, 700) + text(592, 146, "verified, with receipts", 13)
    # task cards
    b += text(30, 238, "TASKS · run by the Behavior Tree", 11, MUTED, 700, "start", 'letter-spacing=".1em"')
    cards = [("Find a table", "restaurant", "running", TEAL, 30), ("Book a taxi", "needs the time", "waiting", AMBER, 260), ("Tell Anna", "after table", "blocked", MUTED, 490)]
    for t, sub, st, c, x in cards:
        b += box(x, 252, 200, 92, r=12, stroke=c, sw=1.8)
        b += text(x + 100, 282, t, 16, TEXT, 700) + text(x + 100, 304, sub, 12, MUTED)
        b += chip(x + 50, 314, st, c, 100)
    b += line("M130 346 V372 H360", LINE, True, False) + line("M360 346 V372", LINE, True, False)
    b += box(150, 382, 420, 40, r=10, fill=PANEL) + text(360, 407, "Behavior Tree: next step from recorded outcomes only", 13, MUTED)
    b += f'<circle cx="130" cy="344" r="5" fill="{TEAL}" class="pulse"/>'
    return svg("Goal-oriented orchestration", "A goal becomes a validated plan, tasks run by a behavior tree, and a verified outcome.", b)


def connect():
    b = text(360, 44, "One conversation, every client", 18, TEXT, 700)
    b += text(360, 66, "Each event is delivered to all clients at once", 13, MUTED)
    # central log
    b += box(230, 150, 260, 210, fill=TEAL + "14", stroke=TEAL, r=16, sw=1.8)
    b += text(360, 178, "EVENT LOG", 11, TEAL, 700, "middle", 'letter-spacing=".12em"')
    rows = [("#1", "Find a table"), ("#2", "Taxi at 18:30"), ("#3", "Table confirmed")]
    for i, (n, t) in enumerate(rows):
        y = 192 + i * 52
        b += box(248, y, 224, 40, r=9, fill=PANEL, stroke=LINE) + text(268, y + 25, n, 13, TEAL, 700, "start") + text(296, y + 25, t, 14, TEXT, 500, "start")
    clients = [("Phone", 70, 118, "approves"), ("Laptop", 70, 262, "types"), ("Watch", 500, 190, "glances")]
    pos = {"Phone": (30, 110), "Laptop": (30, 270), "Watch": (550, 190)}
    for name, (x, y) in pos.items():
        b += box(x, y, 140, 76, r=14, stroke=VIOLET, fill=VIOLET + "1a", sw=1.8)
        b += text(x + 70, y + 34, name, 17, TEXT, 700)
        b += text(x + 70, y + 56, {"Phone": "approves the offer", "Laptop": "asks for a table", "Watch": "shows the status"}[name], 12, MUTED)
    b += line("M170 148 C200 148 200 215 230 215", VIOLET, True) + line("M170 308 C200 308 200 300 230 300", VIOLET, True)
    b += line("M490 255 C520 255 520 228 550 228", VIOLET, True)
    for cx, cy in [(200, 190), (200, 304), (520, 242)]:
        b += f'<circle cx="{cx}" cy="{cy}" r="4.5" fill="{TEAL}" class="pulse"/>'
    b += text(360, 396, "A client that reconnects continues from its last event number", 13, MUTED)
    return svg("Real-time interaction", "Phone, laptop and watch all follow one numbered event stream.", b)


def fleets():
    b = text(360, 44, "Define centrally. Fleets pull.", 18, TEXT, 700)
    b += text(360, 66, "Each fleet dials out, checks the digest and applies the release", 13, MUTED)
    b += box(150, 90, 420, 84, fill=BLUE + "1f", stroke=BLUE, r=16, sw=1.8)
    b += text(360, 120, "CONTROL PLANE", 11, BLUE, 700, "middle", 'letter-spacing=".12em"')
    b += text(360, 148, "Agents · versions · rollouts", 15, TEXT, 600)
    fl = [("EU region", 30, TEAL, "pulling v12", False), ("US region", 260, TEAL, "pulling v12", False), ("Factory edge", 490, AMBER, "offline, keeps running", True)]
    for name, x, c, st, off in fl:
        b += box(x, 250, 200, 150, r=16, stroke=c, fill=PANEL, sw=1.8)
        b += text(x + 100, 280, name, 16, TEXT, 700)
        b += box(x + 20, 296, 160, 32, r=8, fill=c + "26", stroke=c) + text(x + 100, 317, "Fleet Agent", 13, c, 600)
        b += box(x + 20, 338, 72, 40, r=8) + text(x + 56, 363, "Engine", 12, MUTED)
        b += box(x + 108, 338, 72, 40, r=8) + text(x + 144, 363, "Database", 12, MUTED)
        cx = x + 100
        if off:
            b += f'<path d="M{cx} 250 V200" stroke="{LINE}" stroke-width="2" stroke-dasharray="3 6" stroke-linecap="round"/>'
            b += text(cx, 234, "✕ link down", 12, RED, 600)
        else:
            b += line(f"M{cx} 250 V176", c, True)
            b += f'<circle cx="{cx}" cy="212" r="4.5" fill="{c}" class="pulse"/>'
            b += text(cx + 12, 224, st, 12, c, 600, "start")
    b += text(360, 424, "On reconnect the edge pulls the latest version and catches up", 13, MUTED)
    return svg("Control plane and fleets", "A control plane at the top; fleets in two regions pull the desired state, while an edge fleet works offline.", b)


for name, fn in [("durable-execution", durable), ("goal-orchestration", orchestrate), ("multi-client-sync", connect), ("distributed-fleets", fleets)]:
    with open(os.path.join(OUT, f"{name}-dark.svg"), "w") as f:
        f.write(fn())
    print("wrote", name)
