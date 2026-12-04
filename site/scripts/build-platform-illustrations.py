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
W, H_ = 720, 440

STYLE = f"""<style>
.rx text{{font-family:{FONT}}}
.rx .pulse{{animation:pulse 2.4s ease-in-out infinite}}
@keyframes pulse{{0%,100%{{opacity:.35}}50%{{opacity:1}}}}
.rx .dash{{stroke-dasharray:6 6;animation:dash 1.2s linear infinite}}
@keyframes dash{{to{{stroke-dashoffset:-12}}}}
.rx .hx{{cursor:pointer;outline:none;transition:opacity .2s,filter .2s}}
.rx:has(.hx:hover) .hx:not(:hover),.rx:has(.hx:focus) .hx:not(:focus){{opacity:.38}}
.rx .hx:hover,.rx .hx:focus{{filter:drop-shadow(0 0 7px rgba(129,140,248,.6))}}
.rx .tip{{opacity:0;pointer-events:none;transition:opacity .15s}}
@media (prefers-reduced-motion:reduce){{.rx .pulse,.rx .dash{{animation:none}}.rx .hx,.rx .tip{{transition:none}}}}
</style>"""


SLUG = ""
TIPS = []


def H(inner, tip, cx, top, bot):
    """Make a part of the drawing hoverable: dims the rest and shows a one-line explanation."""
    n = len(TIPS)
    TIPS.append((n, tip, cx, top, bot))
    return f'<g class="hx" id="{SLUG}-h{n}" tabindex="0" role="img" aria-label="{tip}">{inner}</g>'


def tips_markup():
    out, css = "", ""
    for n, tip, cx, top, bot in TIPS:
        w = 9 + 6.9 * len(tip)
        w = min(w, W - 20)
        x = min(max(cx - w / 2, 10), W - 10 - w)
        y = top - 38 if top - 38 >= 8 else bot + 10
        out += (f'<g class="tip" id="{SLUG}-t{n}"><rect x="{x:.0f}" y="{y:.0f}" width="{w:.0f}" height="28" rx="8" fill="#E8ECFF" stroke="{VIOLET}" stroke-width="1.5"/>'
                f'<text x="{x + w / 2:.0f}" y="{y + 18:.0f}" font-size="12.5" font-weight="600" fill="#1E1B4B" text-anchor="middle">{tip}</text></g>')
        css += f".rx:has(#{SLUG}-h{n}:hover) #{SLUG}-t{n},.rx:has(#{SLUG}-h{n}:focus) #{SLUG}-t{n}{{opacity:1}}"
    return out, f"<style>{css}</style>" if css else ""


def svg(title, desc, body, defs=""):
    tips, tcss = tips_markup()
    g, a = f"{SLUG}-g", f"{SLUG}-a"
    return (f'<svg xmlns="http://www.w3.org/2000/svg" class="rx ds-illustration{' rx--wide' if W > 800 else ''}" viewBox="0 0 {W} {H_}" role="group" aria-label="{title}">'
            f'<title>{title}</title><desc>{desc}</desc>{STYLE}{tcss}'
            f'<defs><radialGradient id="{g}" cx="50%" cy="0%" r="90%"><stop offset="0" stop-color="#1B2447"/><stop offset="1" stop-color="{BG}"/></radialGradient>'
            f'<marker id="{a}" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0 1 L9 5 L0 9z" fill="{MUTED}"/></marker>{defs}</defs>'
            f'<rect width="{W}" height="{H_}" rx="18" fill="url(#{g})"/>{body}{tips}</svg>')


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
    m = f' marker-end="url(#{SLUG}-a)"' if arrow else ""
    return f'<path d="{d}" fill="none" stroke="{color}" stroke-width="{sw}" stroke-linecap="round"{cls}{m}/>'


def durable():
    b = text(360, 44, "Dinner with Anna: book the table", 18, TEXT, 700)
    b += text(360, 66, "One goal, two workers, nothing booked twice", 13, MUTED)
    # lanes
    b += box(30, 92, 660, 78, r=14) + text(52, 118, "WORKER A", 11, VIOLET, 700, "start", 'letter-spacing=".1em"')
    b += box(30, 182, 660, 78, r=14) + text(52, 208, "WORKER B", 11, TEAL, 700, "start", 'letter-spacing=".1em"')
    b += H(box(60, 126, 190, 32, fill=VIOLET + "33", stroke=VIOLET, r=8) + text(155, 147, "Send booking · key k-17", 13), "The call is recorded and authorized first, under key k-17", 155, 126, 158)
    b += H(f'<g stroke="{RED}" stroke-width="3" stroke-linecap="round"><path d="M276 130 l22 22 M298 130 l-22 22"/></g>' + text(287, 120, "crash", 12, RED, 600), "The worker dies mid-call. Its lease expires and a fence blocks it", 287, 108, 152)
    b += H(box(330, 216, 150, 32, fill=AMBER + "26", stroke=AMBER, r=8) + text(405, 237, "Outcome: UNKNOWN", 13, AMBER, 600), "The reply never arrived: unknown, not failed. Nothing is sent twice", 405, 216, 248)
    b += line("M287 160 C287 190 330 200 330 228", RED, True)
    b += text(250, 196, "lease expires, old worker fenced", 12, MUTED, 500, "end")
    b += H(box(510, 216, 150, 32, fill=GREEN + "26", stroke=GREEN, r=8) + text(585, 237, "Asks, then confirms", 13, GREEN, 600), "The replacement asks the restaurant what happened", 585, 216, 248)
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
        tipt = {"intent": "Written down before anything is sent", "sent": "Sent under the same key on every retry", "unknown": "No reply: the outcome stays unknown", "checked": "The provider is asked what happened", "confirmed": "The answer is recorded; the goal moves on"}[s]
        b += H(f'<circle cx="{x}" cy="350" r="11" fill="{c}" fill-opacity=".25" stroke="{c}" stroke-width="2"' + (' class="pulse"' if s == "unknown" else "") + "/>" + text(x, 384, s, 14, TEXT, 600), tipt, x, 336, 390)
    b += text(360, 402, "same key on every retry", 12, MUTED)
    return svg("Durable execution", "A worker crashes mid-booking; the outcome is recorded as unknown, a replacement asks the restaurant and confirms once.", b)


def orchestrate():
    b = text(360, 44, "From a goal to a verified outcome", 18, TEXT, 700)
    b += text(360, 66, "The model proposes. Code checks, schedules and verifies.", 13, MUTED)
    b += H(box(30, 100, 190, 64, fill=VIOLET + "26", stroke=VIOLET) + text(125, 128, "Goal", 11, VIOLET, 700) + text(125, 150, "Dinner with Anna", 15, TEXT, 600), "The Goal Manager remembers it and checks whether it is met", 125, 100, 164)
    b += line("M220 132 H258", VIOLET)
    b += H(box(262, 100, 190, 64) + text(357, 124, "Plan", 11, MUTED, 700) + text(357, 146, "proposed by the model", 13) + chip(287, 172, "✓ checked by code", GREEN, 140), "Code checks dates and values against your request first", 357, 100, 196)
    b += line("M452 132 H490", VIOLET)
    b += H(box(494, 100, 196, 64, fill=GREEN + "1f", stroke=GREEN) + text(592, 124, "Outcome", 11, GREEN, 700) + text(592, 146, "verified, with receipts", 13), "Done only when recorded results show the goal is met", 592, 100, 164)
    # task cards
    b += text(30, 238, "TASKS · run by the Behavior Tree", 11, MUTED, 700, "start", 'letter-spacing=".1em"')
    cards = [("Find a table", "restaurant", "running", TEAL, 30), ("Book a taxi", "needs the time", "waiting", AMBER, 260), ("Tell Anna", "after table", "blocked", MUTED, 490)]
    for t, sub, st, c, x in cards:
        tp = {"running": "Runs now: nothing it depends on is open", "waiting": "Waits for an input; the plan keeps moving elsewhere", "blocked": "Held until the table is confirmed, never on a guess"}[st]
        b += H(box(x, 252, 200, 92, r=12, stroke=c, sw=1.8) + text(x + 100, 282, t, 16, TEXT, 700) + text(x + 100, 304, sub, 12, MUTED) + chip(x + 50, 314, st, c, 100), tp, x + 100, 252, 344)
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
        b += H(box(248, y, 224, 40, r=9, fill=PANEL, stroke=LINE) + text(268, y + 25, n, 13, TEAL, 700, "start") + text(296, y + 25, t, 14, TEXT, 500, "start"), f"Event {n}: every client receives it at the same time", 360, y, y + 40)
    clients = [("Phone", 70, 118, "approves"), ("Laptop", 70, 262, "types"), ("Watch", 500, 190, "glances")]
    pos = {"Phone": (30, 110), "Laptop": (30, 270), "Watch": (550, 190)}
    for name, (x, y) in pos.items():
        tp = {"Phone": "Sends its approval as a command with its own id", "Laptop": "Starts the goal; the others see it at once", "Watch": "A small client of the same shared state"}[name]
        b += H(box(x, y, 140, 76, r=14, stroke=VIOLET, fill=VIOLET + "1a", sw=1.8) + text(x + 70, y + 34, name, 17, TEXT, 700) + text(x + 70, y + 56, {"Phone": "approves the offer", "Laptop": "asks for a table", "Watch": "shows the status"}[name], 12, MUTED), tp, x + 70, y, y + 76)
    b += line("M170 148 C200 148 200 215 230 215", VIOLET, True) + line("M170 308 C200 308 200 300 230 300", VIOLET, True)
    b += line("M490 255 C520 255 520 228 550 228", VIOLET, True)
    for cx, cy in [(200, 190), (200, 304), (520, 242)]:
        b += f'<circle cx="{cx}" cy="{cy}" r="4.5" fill="{TEAL}" class="pulse"/>'
    b += text(360, 396, "A client that reconnects continues from its last event number", 13, MUTED)
    return svg("Real-time interaction", "Phone, laptop and watch all follow one numbered event stream.", b)


def fleets():
    b = text(360, 44, "Define centrally. Fleets pull.", 18, TEXT, 700)
    b += text(360, 66, "Each fleet dials out, checks the digest and applies the release", 13, MUTED)
    b += H(box(150, 90, 420, 84, fill=BLUE + "1f", stroke=BLUE, r=16, sw=1.8) + text(360, 120, "CONTROL PLANE", 11, BLUE, 700, "middle", 'letter-spacing=".12em"') + text(360, 148, "Agents · versions · rollouts", 15, TEXT, 600), "Decides what should run. It holds no credentials for the fleets", 360, 90, 174)
    fl = [("EU region", 30, TEAL, "pulling v12", False), ("US region", 260, TEAL, "pulling v12", False), ("Factory edge", 490, AMBER, "offline, keeps running", True)]
    for name, x, c, st, off in fl:
        tp = "Offline: keeps running its release, then catches up" if off else "Dials out, pulls the desired state and checks the digest"
        b += H(box(x, 250, 200, 150, r=16, stroke=c, fill=PANEL, sw=1.8) + text(x + 100, 280, name, 16, TEXT, 700)
               + box(x + 20, 296, 160, 32, r=8, fill=c + "26", stroke=c) + text(x + 100, 317, "Fleet Agent", 13, c, 600)
               + box(x + 20, 338, 72, 40, r=8) + text(x + 56, 363, "Engine", 12, MUTED)
               + box(x + 108, 338, 72, 40, r=8) + text(x + 144, 363, "Database", 12, MUTED), tp, x + 100, 250, 400)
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



def title(t, sub):
    return text(360, 44, t, 18, TEXT, 700) + text(360, 66, sub, 13, MUTED)


def label(x, y, s, color=MUTED, anchor="start"):
    return text(x, y, s, 11, color, 700, anchor, 'letter-spacing=".1em"')


def assistant():
    b = title("An evening arranged in one conversation", "Three goals, any device, nothing guessed")
    devs = [("Laptop", "asks for a table", 30), ("Phone", "approves, one by one", 260), ("Later", "asks where things stand", 490)]
    for n, sub, x in devs:
        b += H(box(x, 92, 200, 62, r=12, stroke=VIOLET, fill=VIOLET + "1a", sw=1.8) + text(x + 100, 120, n, 16, TEXT, 700) + text(x + 100, 140, sub, 12, MUTED), {"Laptop": "Three goals start from one request", "Phone": "Each approval covers one action only", "Later": "Any device gets the same honest status"}[n], x + 100, 92, 154)
        b += line(f"M{x + 100} 154 V186", VIOLET, True)
    b += box(30, 188, 660, 56, r=14, fill=TEAL + "14", stroke=TEAL, sw=1.8) + label(360, 210, "ONE PERSISTENT CONVERSATION", TEAL, "middle") + text(360, 232, "messages, approvals and goals stay in one record", 13)
    goals = [("Table for two", "UNKNOWN", "reply lost, checking", AMBER, 30), ("Taxi", "CONFIRMED", "operator receipt", GREEN, 260), ("Message to Maria", "ON HOLD", "waits for the table", MUTED, 490)]
    for n, st, sub, c, x in goals:
        b += line(f"M{x + 100} 244 V278", c, False)
        b += H(box(x, 280, 200, 110, r=14, stroke=c, sw=1.8) + text(x + 100, 312, n, 16, TEXT, 700) + chip(x + 50, 324, st, c, 100) + text(x + 100, 372, sub, 12, MUTED), {"UNKNOWN": "A lost reply stays unknown, so no second table is booked", "CONFIRMED": "Confirmed with the operator's receipt", "ON HOLD": "Not sent: it would pass a guess along as a fact"}[st], x + 100, 280, 390)
    b += f'<circle cx="130" cy="324" r="0"/>'
    b += text(360, 418, "A table that might exist is never booked twice", 13, MUTED)
    return svg("Persistent AI assistant", "A laptop, a phone and a later check-in share one conversation with three goals in different states.", b)


def customer():
    b = title("One customer journey", "The case follows the customer, not the channel")
    steps = [("Chat", "reports a double charge", 40), ("Voice", "continues the same case", 270), ("Mobile", "approves the tariff offer", 500)]
    b += line("M130 130 H590", LINE, False, False, 3)
    for n, sub, x in steps:
        cx = x + 90
        b += f'<circle cx="{cx}" cy="130" r="14" fill="{VIOLET}" fill-opacity=".25" stroke="{VIOLET}" stroke-width="2.5"/>'
        b += H(box(x, 164, 180, 62, r=12, stroke=VIOLET, fill=VIOLET + "1a", sw=1.8) + text(cx, 190, n, 16, TEXT, 700) + text(cx, 210, sub, 12, MUTED), {"Chat": "The first channel opens the case", "Voice": "The agent reads the same open work, not a summary", "Mobile": "An approval card, accepted only from the account holder"}[n], cx, 164, 226)
        b += line(f"M{cx} 226 V262", VIOLET, True)
    b += box(30, 264, 660, 130, r=16, fill=TEAL + "14", stroke=TEAL, sw=1.8) + label(52, 290, "ONE CASE · SHARED OPEN WORK", TEAL)
    b += H(box(52, 304, 300, 66, r=10) + text(202, 330, "Double charge", 15, TEXT, 700) + chip(152, 340, "under review", AMBER, 100), "Moves at its own speed, independent of the tariff", 202, 304, 370)
    b += H(box(368, 304, 300, 66, r=10) + text(518, 330, "Tariff switch", 15, TEXT, 700) + chip(418, 340, "confirmed for the 1st", GREEN, 200), "Confirmed after the account holder approved it", 518, 304, 370)
    b += text(360, 414, "Only the account holder can approve the switch", 13, MUTED)
    return svg("Omnichannel customer service", "Chat, voice and mobile all read one case with a disputed charge under review and a confirmed tariff switch.", b)


def voice():
    b = title("A call is short. The work is not.", "Fast path in front, durable work behind")
    b += box(30, 100, 130, 70, r=14, stroke=VIOLET, fill=VIOLET + "1a", sw=1.8) + text(95, 130, "Caller", 16, TEXT, 700) + text(95, 152, "asks for a table", 12, MUTED)
    b += label(220, 100, "HOT PATH · MILLISECONDS", TEAL)
    b += H(box(200, 112, 170, 58, r=12, stroke=TEAL, fill=TEAL + "14", sw=1.8) + text(285, 138, "Voice gateway", 15, TEXT, 700) + text(285, 157, "speech and presence", 12, MUTED), "Progress and presence are short-lived, not written at every word", 285, 112, 170)
    b += H(box(420, 100, 270, 70, r=14, stroke=TEAL, sw=1.8) + text(555, 126, "Call screen", 14, TEXT, 700) + box(470, 136, 170, 26, r=13, fill=TEAL, stroke=TEAL) + text(555, 154, "Approve table", 13, BG, 700), "Synchronized with what the agent says during the call", 555, 100, 170)
    b += line("M160 135 H196", TEAL) + line("M370 141 H416", TEAL)
    b += f'<path d="M545 214 V250" stroke="{LINE}" stroke-width="2" stroke-dasharray="4 6"/>'
    b += text(360, 214, "call ends", 12, RED, 600, "end", 'transform="translate(-20,0)"')
    b += f'<path d="M30 226 H690" stroke="{RED}" stroke-opacity=".5" stroke-dasharray="5 6" stroke-width="2"/>'
    b += label(30, 262, "DURABLE PATH · MINUTES OR DAYS", AMBER)
    b += box(30, 274, 660, 116, r=16, stroke=AMBER, fill=AMBER + "10", sw=1.8)
    items = [("Goal accepted", GREEN, 60), ("Waiting for restaurant", AMBER, 250), ("Report on call-back", VIOLET, 440)]
    for t, c, x in items:
        b += H(box(x, 308, 180, 52, r=10, stroke=c, fill=PANEL) + text(x + 90, 339, t, 12.5, TEXT, 600), {"Goal accepted": "Claimed by the engine, not by the call session", "Waiting for restaurant": "Recorded work that survives restarts", "Report on call-back": "The agent reports what is confirmed and what is waiting"}[t], x + 90, 308, 360)
    b += line("M240 334 H248", MUTED) + line("M430 334 H438", MUTED)
    b += text(360, 414, "The call can hang up. The goal keeps running in the engine.", 13, MUTED)
    return svg("Voice AI and telecommunications", "A fast voice path with a call screen, and a durable path that keeps working after the call ends.", b)


def automation():
    b = title("Replace a booking without double-booking", "Plan, check, ask, recover")
    steps = [("Request", "switch Italian to German", VIOLET), ("Plan", "model proposes, code checks", TEAL), ("Behavior Tree", "looks up the old request first", TEAL), ("Approval", "cancellation fee", AMBER), ("Recovery", "worker restarts", RED), ("Done", "one table, receipts", GREEN)]
    for i, (n, sub, c) in enumerate(steps):
        x = 24 + i * 112
        words = sub.split(" ")
        mid = (len(words) + 1) // 2
        tp = {"Request": "Switch dinner while the first table is still unanswered", "Plan": "Code validates structure, dates and values", "Behavior Tree": "Blocks the new booking while the old one might apply", "Approval": "The fee needs consent; waiting holds no worker", "Recovery": "A replacement continues from the same operation keys", "Done": "One table, with receipts for what happened"}[n]
        b += H(box(x, 108, 100, 112, r=12, stroke=c, sw=1.8) + text(x + 50, 136, n, 13, TEXT, 700) + text(x + 50, 160, " ".join(words[:mid]), 11, MUTED) + text(x + 50, 176, " ".join(words[mid:]), 11, MUTED)
               + f'<circle cx="{x + 50}" cy="202" r="6" fill="{c}"' + (' class="pulse"' if n == "Approval" else "") + "/>", tp, x + 50, 108, 220)
        if i:
            b += line(f"M{x - 12} 164 H{x - 2}", MUTED)
    b += box(30, 252, 320, 130, r=14) + label(50, 278, "WHY NOT RETRY?") + text(190, 312, "The old request may still apply.", 14, TEXT, 600) + text(190, 336, "The new booking waits until its", 13, MUTED) + text(190, 356, "outcome is known.", 13, MUTED)
    b += box(370, 252, 320, 130, r=14, stroke=GREEN, fill=GREEN + "10", sw=1.8) + label(390, 278, "AFTER THE RESTART", GREEN) + text(530, 312, "The replacement rebuilds from", 14, TEXT, 600) + text(530, 336, "the record and continues under", 13, MUTED) + text(530, 356, "the same operation keys.", 13, MUTED)
    b += text(360, 414, "Waiting for the approval does not hold a worker", 13, MUTED)
    return svg("Long-running agentic automation", "A booking swap flows through plan, approval and recovery without booking twice.", b)


def enterprise():
    b = title("From draft to production across teams", "One foundation for every team")
    teams = [("Product team A", 30), ("Product team B", 260), ("Platform team", 490)]
    for n, x in teams:
        b += H(box(x, 90, 200, 52, r=12, stroke=VIOLET, fill=VIOLET + "1a", sw=1.8) + text(x + 100, 121, n, 15, TEXT, 700), "Describes its agent in a file; applying it twice changes nothing" if "Product" in n else "Publishes versions and decides what is promoted", x + 100, 90, 142)
        b += line(f"M{x + 100} 142 V170", VIOLET, True)
    b += box(30, 172, 660, 80, r=16, stroke=BLUE, fill=BLUE + "1a", sw=1.8) + label(360, 196, "CONTROL PLANE", BLUE, "middle")
    for t, x in [("Immutable versions", 60), ("Evaluate", 270), ("Promote with canary", 450)]:
        w = 190 if x != 270 else 150
        b += box(x, 206, 200 if x == 450 else w, 32, r=8) + text(x + (100 if x == 450 else w / 2), 227, t, 13)
    fl = [("dev", GREEN, 30), ("production EU", TEAL, 260), ("factory edge", AMBER, 490)]
    for n, c, x in fl:
        b += line(f"M{x + 100} 252 V282", c, True)
        b += H(box(x, 284, 200, 62, r=14, stroke=c, sw=1.8) + text(x + 100, 310, n, 15, TEXT, 700) + text(x + 100, 331, "Fleet Agent pulls and verifies", 12, MUTED), "Each environment checks the release digest before applying it", x + 100, 284, 346)
    b += H(box(30, 366, 660, 40, r=12, stroke=RED, fill=RED + "10") + text(360, 391, "Row-level security per account · every change records who made it", 13, TEXT, 500), "Account-scoped data is enforced by the database itself", 360, 366, 406)
    return svg("Internal enterprise agent platforms", "Several teams ship through one control plane to dev, production and edge fleets, with security applied throughout.", b)


def architecture():
    global W, H_
    W, H_ = 960, 500
    b = title("Two planes, replaceable parts at every edge", "Clients talk to the data plane. The control plane decides what should run.").replace('x="360"', 'x="480"')
    clients = [("Web", "text and UI", 30), ("Mobile", "text and UI", 265), ("Voice", "media and events", 500), ("Other agents", "agent protocols", 735)]
    for n, sub, x in clients:
        b += H(box(x, 86, 195, 54, r=12, stroke=VIOLET, fill=VIOLET + "1a", sw=1.8) + text(x + 97, 111, n, 15, TEXT, 700) + text(x + 97, 130, sub, 12, MUTED), f"{n}: a client of the same shared conversation", x + 97, 86, 140)
        b += f'<path d="M{x + 97} 140 V156" stroke="{LINE}" stroke-width="2"/>'
    b += f'<path d="M127 156 H832" stroke="{LINE}" stroke-width="2"/>' + line("M230 156 V208", MUTED)
    # data plane
    b += box(30, 178, 610, 296, r=18, stroke=TEAL, fill=TEAL + "0d", sw=1.6) + label(50, 200, "DATA PLANE · RUNTIME FLEET", TEAL)
    layers = [("Connectivity and interaction", "protocol adapters · shared state · replay", 214, "Gateway role: one numbered stream per conversation"),
              ("Goal and task orchestration", "planning · capabilities · delegation", 280, "Models propose; code validates and schedules"),
              ("Durable engine and agent runtime", "execution state · harnesses · recovery", 346, "Engine role: leases, fences and the operation ledger"),
              ("Execution providers", "processes · sandboxes · external services", 412, "Replaceable behind a small interface")]
    for k, (n, sub, y, tp) in enumerate(layers):
        hl = k == 2
        b += H(box(50, y, 370, 52, r=12, stroke=TEAL if not hl else VIOLET, fill=PANEL if not hl else VIOLET + "26", sw=1.8) + text(235, y + 22, n, 14.5, TEXT, 700) + text(235, y + 40, sub, 11.5, MUTED), tp, 235, y, y + 52)
        if k < 3:
            b += line(f"M235 {y + 52} V{y + 66}", MUTED, False, True, 1.6)
    b += H(box(450, 214, 170, 126, r=14, stroke=VIOLET, fill=VIOLET + "1a", sw=1.8) + text(535, 240, "Fleet Agent", 15, TEXT, 700)
           + text(535, 264, "connects and registers", 12, MUTED) + text(535, 284, "receives desired state", 12, MUTED) + text(535, 304, "reconciles locally", 12, MUTED) + text(535, 324, "reports status", 12, MUTED),
           "Only dials out, so it works behind a firewall", 535, 214, 340)
    b += H(box(450, 360, 170, 104, r=14) + text(535, 388, "Local configuration", 13.5, TEXT, 700) + text(535, 412, "applied revisions", 12, MUTED) + text(535, 432, "runtime reads locally", 12, MUTED)
           + f'<circle cx="535" cy="450" r="4" fill="{GREEN}" class="pulse"/>', "Keeps running its release when the link drops", 535, 360, 464)
    b += line("M535 340 V358", MUTED, False, True, 1.6)
    # control plane
    b += box(690, 178, 240, 296, r=18, stroke=BLUE, fill=BLUE + "0d", sw=1.6) + label(710, 200, "CONTROL PLANE", BLUE)
    cp = [("Management API", "CLI · UI · MCP", 214, "Reached by the web console, the CLI and an MCP server"),
          ("Desired state", "definitions · versions", 280, "Versions are fixed and identified by a digest"),
          ("Fleet coordination", "assignments · policies", 346, "Decides which fleet gets which release"),
          ("Observed state", "health · applied revisions", 412, "What each fleet reports back")]
    for n, sub, y, tp in cp:
        b += H(box(710, y, 200, 52, r=12, stroke=BLUE, sw=1.8) + text(810, y + 22, n, 14.5, TEXT, 700) + text(810, y + 40, sub, 11.5, MUTED), tp, 810, y, y + 52)
    b += line("M620 277 H688", BLUE, True, True, 2) + f'<path d="M688 277 L620 277" stroke="none"/>' + text(654, 266, "pull", 11, BLUE, 700)
    b += f'<circle cx="654" cy="277" r="4" fill="{BLUE}" class="pulse"/>'
    b += text(480, 492, "Own databases per plane · management traffic only crosses between them", 12.5, MUTED)
    out = svg("Platform architecture", "Clients connect to the data plane of a runtime fleet, whose Fleet Agent pulls desired state from the control plane.", b)
    W, H_ = 720, 440
    return out


def reconciliation():
    b = title("Desired state in, observed state out", "A Fleet Agent converges its runtime on what the control plane wants")
    cols = [("CONTROL PLANE", 90, BLUE), ("FLEET AGENT", 270, VIOLET), ("LOCAL STORE", 450, TEAL), ("RUNTIME", 630, GREEN)]
    for n, x, c in cols:
        b += box(x - 70, 84, 140, 30, r=10, stroke=c, fill=c + "1f", sw=1.6) + text(x, 104, n, 11.5, c, 700, "middle", 'letter-spacing=".08em"')
        b += f'<path d="M{x} 114 V392" stroke="{LINE}" stroke-width="1.5" stroke-dasharray="3 6"/>'
    msgs = [(270, 90, 150, "1  Connect, register", VIOLET, "The agent dials out and registers. The control plane never dials in"),
            (90, 270, 196, "2  Assigned revision", BLUE, "The control plane answers with the desired revision for this fleet"),
            (270, 450, 242, "3  Validate, store", TEAL, "The agent checks the digest and keeps the revision on its own disk"),
            (270, 630, 288, "4  Reconcile runtime", GREEN, "The runtime is brought to the stored revision, step by step"),
            (630, 270, 334, "5  Report actual status", GREEN, "The runtime says what is really running and whether it is ready"),
            (270, 90, 380, "6  Report observed revision", VIOLET, "The control plane learns which revision was applied, not only requested")]
    for x1, x2, y, lab, c, tp in msgs:
        mid = (x1 + x2) / 2
        d = f"M{x1} {y} H{x2 + (-8 if x2 > x1 else 8)}"
        b += H(f'<rect x="{min(x1, x2) + 6}" y="{y - 22}" width="{abs(x2 - x1) - 12}" height="30" fill="transparent"/>' + line(d, c, False, True, 2)
               + text(mid, y - 8, lab, 12, TEXT, 600), tp, mid, y - 22, y + 8)
    b += f'<circle cx="630" cy="334" r="4.5" fill="{GREEN}" class="pulse"/>'
    b += text(360, 424, "Loop: compare desired and observed, retry, converge", 13, MUTED)
    return svg("Fleet reconciliation", "A Fleet Agent registers with the control plane, receives the desired revision, stores it, reconciles the runtime and reports what it observed.", b)


def ecosystem():
    b = title("Connect without lock-in", "Open interfaces on both sides of one boundary")
    top = [("Models & inference", "providers behind adapters", 30, "Providers sit behind adapters, so one can be swapped without touching agents"),
           ("Tools & capabilities", "typed operations · MCP", 260, "Typed operations and skills, with MCP servers where they fit"),
           ("Other agents", "delegation · A2A", 490, "Delegation to other agents, over A2A where it applies")]
    bot = [("Applications & clients", "AG-UI · A2UI", 30, "Interaction and UI protocols such as AG-UI and A2UI, where they apply"),
           ("Real-time channels", "audio · text · data", 260, "Audio, text and data channels, over WebRTC where it applies"),
           ("Execution environments", "local · cloud · Kubernetes", 490, "Runs locally, in the cloud or on Kubernetes, through provider adapters")]
    for n, sub, x, tp in top:
        b += H(box(x, 92, 200, 74, r=14, stroke=BLUE, fill=BLUE + "14", sw=1.8) + text(x + 100, 124, n, 15.5, TEXT, 700) + text(x + 100, 146, sub, 12, MUTED), tp, x + 100, 92, 166)
        b += line(f"M{x + 100} 166 V196 H360 V212", BLUE, True, False, 1.8)
    b += H(box(30, 212, 660, 88, r=18, stroke=VIOLET, fill=VIOLET + "22", sw=2) + label(360, 238, "ROBOTELOS", VIOLET, "middle") + text(360, 264, "Open integration boundaries", 18, TEXT, 700)
           + text(360, 286, "interaction · capability · execution provider contracts", 12.5, MUTED), "Three kinds of contract, so each side can change without the other", 360, 212, 300)
    for n, sub, x, tp in bot:
        b += line(f"M360 300 V316 H{x + 100} V338", VIOLET, True, True, 1.8)
        b += H(box(x, 340, 200, 74, r=14, stroke=TEAL, fill=TEAL + "14", sw=1.8) + text(x + 100, 372, n, 15.5, TEXT, 700) + text(x + 100, 394, sub, 12, MUTED), tp, x + 100, 340, 414)
    b += f'<circle cx="360" cy="256" r="0"/>'
    return svg("Open ecosystem", "Models, tools and other agents connect on one side and applications, real-time channels and execution environments on the other, all through open interface contracts.", b)


for name, fn in [("durable-execution", durable), ("goal-orchestration", orchestrate), ("multi-client-sync", connect), ("distributed-fleets", fleets),
                 ("story-persistent-assistant", assistant), ("story-customer-journey", customer), ("story-voice-multimodal", voice),
                 ("story-agentic-automation", automation), ("story-enterprise-platform", enterprise), ("platform-architecture", architecture),
                 ("fleet-reconciliation", reconciliation), ("story-open-ecosystem", ecosystem)]:
    SLUG = name
    TIPS.clear()
    with open(os.path.join(OUT, f"{name}-dark.svg"), "w") as f:
        f.write(fn())
    print("wrote", name)
