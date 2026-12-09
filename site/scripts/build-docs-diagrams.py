#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Writes the documentation diagrams (site/layouts/_partials/diagrams/*.html) in the
# diagram-design profile of site/diagram-design/robotelos-profile.md: dark paper, hairline
# nodes, orthogonal connectors and one accent focal node per diagram.
#
#   python3 scripts/build-docs-diagrams.py
#
# Edit a diagram here and rerun, instead of editing the generated SVG. The script fails when a
# label does not fit its node. The exploded stack, the hero, the Venn, the layer stack, the
# multi-client and execution timelines are written by hand or by their own script.
import html, os, sys

OUT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "layouts", "_partials", "diagrams")
SANS = "system-ui, sans-serif"
MONO = "ui-monospace, monospace"
INK, MUTED, SOFT = "#fafafa", "#a1a1aa", "#71717a"
RULE = "rgba(250,250,250,0.22)"
HAIR = "rgba(250,250,250,0.12)"
ACC, ACC_TINT, LINK = "#22d3ee", "rgba(6,182,212,0.10)", "#67e8f9"

errors = []

# One sentence per node, shown when a reader hovers, focuses or steps to it. Keyed by (diagram, node title).
TIPS = {
    ("agent-lifecycle", "Draft"): "The one editable copy. Change it as often as you like; nothing runs from it.",
    ("agent-lifecycle", "Version"): "A frozen, numbered copy of the draft. Publishing never changes an earlier version.",
    ("agent-lifecycle", "dev"): "Try a version here. A rollout to dev is a file you apply.",
    ("agent-lifecycle", "stg"): "An optional rehearsal environment between dev and production.",
    ("agent-lifecycle", "prod"): "Real users. Reached only by promotion, which can require evidence and a person's approval.",
    ("deployment-flow", "Console / CLI"): "You ask for a deployment. It is only a record at this point; nothing has moved yet.",
    ("deployment-flow", "Control plane"): "Stores the desired state. It never connects into a cluster.",
    ("deployment-flow", "Fleet agent"): "Runs inside the cluster, pulls what it should run, applies it and reports back.",
    ("deployment-flow", "Data DB"): "The cluster's own copy of the releases and which one is active.",
    ("fleet-sync-loop", "Change committed"): "A committed change raises the fleet revision and notifies the coordinator.",
    ("fleet-sync-loop", "Watch stream"): "The coordinator tells each waiting agent that something changed, so waiting costs the database nothing.",
    ("fleet-sync-loop", "Agent pulls"): "The agent fetches a snapshot and verifies it before touching anything.",
    ("fleet-sync-loop", "Agent applies"): "The verified release and its pools are applied to the cluster's own database.",
    ("fleet-sync-loop", "Observe stream"): "The agent reports only what changed, so the control plane sees what really runs.",
    ("server-roles", "gateway"): "Accepts client connections and speaks the conversation protocol.",
    ("server-roles", "engine"): "Runs executions and records every step durably.",
    ("approval-anatomy", "Book table for 2, Saturday 19:30"): "What the person sees. The approval is bound to exactly these details, so a changed request needs a new approval.",
}


def esc(s):
    return html.escape(s, quote=False)


def width(s, size, kind):
    f = {"title": 0.6, "sans": 0.55, "mono": 0.62, "eyebrow": 0.62}[kind]
    extra = 0.12 * size * len(s) if kind == "eyebrow" else 0
    return len(s) * size * f + extra


class D:
    def __init__(self, name, uid, w, h, title, desc):
        self.name, self.uid, self.w, self.h, self.title, self.desc = name, uid, w, h, title, desc
        self.zones, self.arrows, self.nodes, self.labels, self.extra = [], [], [], [], []
        self.step = 0

    # ----- primitives
    def text(self, x, y, s, size, fill, family, weight=None, anchor="middle", spacing=None, italic=False):
        a = f'<text x="{x}" y="{y}" fill="{fill}" font-size="{size}" font-family="{family}"'
        if weight: a += f' font-weight="{weight}"'
        if spacing: a += f' letter-spacing="{spacing}"'
        if italic: a += ' font-style="italic"'
        return a + f' text-anchor="{anchor}">{esc(s)}</text>'

    def zone(self, x, y, w, h, label):
        s = f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="8" fill="rgba(250,250,250,0.02)" stroke="{HAIR}" stroke-width="1"/>'
        s += self.text(x + 14, y + 20, label.upper(), 7, SOFT, MONO, anchor="start", spacing="0.12em")
        self.zones.append(s)

    def node(self, x, y, w, h, title, subs=(), eyebrow=None, focal=False, dashed=False, prose=False, quote=(), title_size=12, tip=None):
        lines = []  # (height, drawer)
        if eyebrow: lines.append((12, "eyebrow", eyebrow.upper()))
        lines.append((18, "title", title))
        for t in subs: lines.append((14, "prose" if prose else "mono", t))
        if quote:
            lines.append((10, "gap", ""))
            for t in quote: lines.append((14, "quote", t))
        total = sum(l[0] for l in lines)
        cy = y + (h - total) / 2
        fill = ACC_TINT if focal else "#1f1f1f"
        stroke = ACC if focal else RULE
        sw = 1.2 if focal else 1
        dash = ' stroke-dasharray="5 4"' if dashed else ""
        self.step += 1
        tip = tip or TIPS.get((self.name, title))
        label = title + (". " + tip if tip else "")
        g = f'<g class="dg-step dg-node" tabindex="0" role="group" aria-label="{html.escape(label)}" data-step="{self.step}"'
        if tip:
            g += f' data-tip="{html.escape(tip)}"'
        g += f' style="animation-delay:{(self.step % 5)}s">'
        g += f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="6" fill="{fill}" stroke="{stroke}" stroke-width="{sw}"{dash}/>'
        cx = x + w / 2
        for hgt, kind, t in lines:
            base = cy + hgt - 4
            if kind == "eyebrow":
                g += self.text(cx, round(cy + 8, 1), t, 7, SOFT, MONO, spacing="0.12em")
                fit = width(t, 7, "eyebrow")
            elif kind == "title":
                g += self.text(cx, round(base, 1), t, title_size, INK, SANS, weight=600)
                fit = width(t, title_size, "title")
            elif kind == "mono":
                g += self.text(cx, round(base, 1), t, 9, MUTED, MONO)
                fit = width(t, 9, "mono")
            elif kind == "prose":
                g += self.text(cx, round(base, 1), t, 10, MUTED, SANS)
                fit = width(t, 10, "sans")
            elif kind == "quote":
                g += self.text(cx, round(base, 1), t, 10, SOFT, SANS, italic=True)
                fit = width(t, 10, "sans")
            else:
                fit = 0
            if fit > w - 14:
                errors.append(f"{self.name}: text too wide for node ({fit:.0f} > {w-14}): {t!r}")
            cy += hgt
        if total > h - 8:
            errors.append(f"{self.name}: node {title!r} content {total} too tall for {h}")
        g += "</g>"
        self.nodes.append(g)

    def arrow(self, pts, kind="default", dashed=False, label=None, lx=None, ly=None, anchor="middle", both=False):
        d = "M" + " L".join(f"{x},{y}" for x, y in pts)
        col = {"default": MUTED, "accent": ACC, "link": LINK}[kind]
        mk = {"default": "arrow", "accent": "arrow-accent", "link": "arrow-link"}[kind]
        dash = ' stroke-dasharray="5 4"' if dashed else ""
        self.arrows.append(f'<path d="{d}" fill="none" stroke="{col}" stroke-width="1.2" stroke-linejoin="round"{dash} marker-end="url(#{self.uid}-{mk})"/>')
        if label:
            self.label(lx, ly, label, anchor, accent=(kind == "accent"))

    def label(self, x, y, s, anchor="middle", accent=False):
        w = width(s, 8, "mono") + 8
        rx = x - w / 2 if anchor == "middle" else (x - 4 if anchor == "start" else x - w + 4)
        g = f'<rect x="{round(rx,1)}" y="{y-10}" width="{round(w,1)}" height="14" fill="#171717"/>'
        tx = x if anchor == "middle" else x
        g += self.text(tx, y, s, 8, ACC if accent else MUTED, MONO, anchor=anchor, spacing="0.04em")
        self.labels.append(g)

    def eyebrow(self, x, y, s, anchor="start"):
        self.extra.append(self.text(x, y, s.upper(), 7, SOFT, MONO, anchor=anchor, spacing="0.12em"))

    def note(self, x, y, s, size=10, anchor="middle", fill=SOFT, italic=False):
        self.extra.append(self.text(x, y, s, size, fill, SANS, anchor=anchor, italic=italic))
        if anchor == "middle" and width(s, size, "sans") > self.w - 16:
            errors.append(f"{self.name}: note too wide: {s!r}")

    def lifeline(self, x, y1, y2):
        self.zones.append(f'<line x1="{x}" y1="{y1}" x2="{x}" y2="{y2}" stroke="{HAIR}" stroke-width="1" stroke-dasharray="3 5"/>')

    def msg(self, x1, x2, y, label, kind="default", ret=False):
        d = 6 if x2 > x1 else -6
        self.arrow([(x1 + (0 if x2 > x1 else 0), y), (x2, y)], kind=kind, dashed=ret)
        lx = (x1 + x2) / 2
        w = width(label, 8, "mono")
        if w > abs(x2 - x1) - 12:
            errors.append(f"{self.name}: message label too wide for span: {label!r}")
        self.extra.append(self.text(round(lx, 1), y - 6, label, 8, ACC if kind == "accent" else MUTED, MONO, spacing="0.04em"))

    def render(self):
        s = f"{{{{- /* Generated by scripts/build-docs-diagrams.py. Edit the script, not this file. */ -}}}}\n"
        s += f'<svg class="dd dg" viewBox="0 0 {self.w} {self.h}" role="img" aria-labelledby="{self.uid}-t {self.uid}-d">\n'
        s += f'  <title id="{self.uid}-t">{esc(self.title)}</title>\n  <desc id="{self.uid}-d">{esc(self.desc)}</desc>\n'
        s += f'  {{{{ partial "diagrams/dd-styles.inc.html" (dict "id" "{self.uid}") }}}}\n'
        for part in (self.zones, self.arrows, self.nodes, self.labels, self.extra):
            for p in part:
                s += "  " + p + "\n"
        s += "</svg>\n"
        open(os.path.join(OUT, self.name + ".html"), "w").write(s)


def row_x(n, w, gap, total):
    span = n * w + (n - 1) * gap
    x0 = (total - span) // 2
    x0 -= x0 % 4
    return [x0 + i * (w + gap) for i in range(n)]


# ---------------------------------------------------------------- legacy static SVGs
def agent_lifecycle():
    d = D("agent-lifecycle", "ddal", 840, 204, "Agent lifecycle", "An agent moves from draft to a numbered version, then to dev, optionally staging, and production. Production is reached only by promotion.")
    xs = row_x(5, 120, 52, 840)
    names = [("Draft", ["edit freely"], None), ("Version", ["frozen, numbered"], None), ("dev", ["try it"], None), ("stg", ["rehearse"], "optional"), ("prod", ["real users"], None)]
    y, h = 40, 76
    for i, (x, (t, subs, ey)) in enumerate(zip(xs, names)):
        d.node(x, y, 120, h, t, subs, eyebrow=ey, focal=(t == "prod"), dashed=(t == "stg"))
    for i, lab in enumerate(["publish", "deploy", "promote", "promote"]):
        x1, x2 = xs[i] + 120, xs[i + 1]
        d.arrow([(x1, y + h / 2), (x2, y + h / 2)], kind="accent" if lab == "promote" and i == 3 else "default", label=lab, lx=(x1 + x2) / 2, ly=y + h / 2 - 8)
    d.note(420, 156, "Production is only reached by promotion, which can ask for evidence and an approval.")
    d.note(420, 174, "Rollback returns an environment to its previous version.")
    d.render()


def deployment_flow():
    d = D("deployment-flow", "dddf", 840, 420, "A deployment reaches each cluster", "A deployment is recorded in the control plane database. The fleet agent in each cluster pulls it, applies it to its own data database and reports back.")
    d.zone(500, 24, 320, 156, "Cluster robotelos-nonprod · dev, stg")
    d.zone(500, 200, 320, 156, "Cluster robotelos-prod · prod")
    d.node(20, 148, 140, 64, "Console / CLI", ["deploy v3 to stg"])
    d.node(224, 128, 204, 104, "Control plane", ["PostgreSQL:", "desired state,", "generation, fleet revision"], focal=True)
    for zy, tag in ((24, "A"), (200, "B")):
        d.node(516, zy + 44, 132, 76, "Fleet agent", ["pulls, compiles,", "applies"] if tag == "A" else ["same, own pool"])
        d.node(684, zy + 44, 116, 76, "Data DB", ["releases +", "active pointer"] if tag == "A" else ["own copy"])
        d.arrow([(648, zy + 82), (684, zy + 82)])
    d.arrow([(160, 180), (224, 180)], kind="accent", label="1 record", lx=192, ly=172)
    # pull arrows: agent -> control plane (agents connect out)
    d.arrow([(516, 24 + 70), (472, 24 + 70), (472, 160), (428, 160)], kind="link", label="2 pull", lx=472, ly=84)
    d.arrow([(516, 200 + 70), (472, 200 + 70), (472, 204), (428, 204)], kind="link", label="2 pull", lx=472, ly=262)
    d.note(420, 388, "3 report: each agent sends back the applied generation and whether its pool is ready.", size=10)
    d.note(420, 406, "The control plane never connects into a cluster. Agents connect out.", size=10)
    d.render()


def fleet_sync_loop():
    d = D("fleet-sync-loop", "ddfs", 840, 252, "The fleet sync loop", "A committed change notifies the coordinator, which tells the fleet agent over a watch stream. The agent pulls a snapshot, verifies and applies it, then reports what it observed.")
    xs = row_x(5, 132, 36, 840)
    steps = [("Change committed", ["revision +1, NOTIFY"]), ("Watch stream", ["bookmark to agent"]), ("Agent pulls", ["snapshot, verifies"]), ("Agent applies", ["release + pools"]), ("Observe stream", ["only changes sent"])]
    y, h = 36, 72
    for i, (x, (t, s)) in enumerate(zip(xs, steps)):
        d.node(x, y, 132, h, t, s, eyebrow=f"step {i+1}", focal=(i == 2))
    for i in range(4):
        d.arrow([(xs[i] + 132, y + h / 2), (xs[i + 1], y + h / 2)])
    d.arrow([(xs[4] + 66, y + h), (xs[4] + 66, 140), (xs[0] + 66, 140), (xs[0] + 66, y + h)], dashed=True, label="next change", lx=420, ly=144)
    d.note(420, 182, "Waiting fleets cost the database nothing: one LISTEN connection per coordinator.", size=10)
    d.note(420, 200, "Fallbacks: long poll and unary reports. Transports: gRPC, WebSocket, HTTP+SSE.", size=10)
    d.render()


def server_roles():
    d = D("server-roles", "ddsr", 840, 328, "Two servers and their roles", "The control plane server runs the accounts, executions and fleets roles on its own PostgreSQL. The data plane server runs the gateway and engine roles on a data database per fleet.")
    d.zone(20, 28, 392, 220, "Control plane server · runtime/controlplane/cmd/controlplane")
    d.zone(428, 28, 392, 220, "Data plane server · runtime/dataplane/cmd/dataplane")
    for i, (t, s) in enumerate([("accounts", ["identity, policy"]), ("executions", ["agents, deploys"]), ("fleets", ["sync with agents"])]):
        d.node(36 + i * 124, 52, 112, 60, t, s, eyebrow="role")
    for i, (t, s) in enumerate([("gateway", ["client connections"]), ("engine", ["runs executions"])]):
        d.node(444 + i * 184, 52, 172, 60, t, s, eyebrow="role")
    d.node(36, 160, 360, 72, "Control plane PostgreSQL", ["desired state, revisions, observed status"], focal=True)
    d.node(444, 160, 360, 72, "Data database · one per fleet", ["compiled releases, conversations"], focal=True)
    for cx in (92, 216, 340):
        d.arrow([(cx, 112), (cx, 160)])
    for cx in (530, 714):
        d.arrow([(cx, 112), (cx, 160)])
    d.note(420, 280, "One binary with roles. Development runs all roles in one process; production runs a Deployment per role from the same image.", size=10)
    d.note(420, 298, "Split a role only when it scales, trusts, fails or releases differently.", size=10)
    d.render()


# ---------------------------------------------------------------- legacy dg partials
def approval_anatomy():
    d = D("approval-anatomy", "ddaa", 820, 272, "Anatomy of an approval", "An approval is bound to the action, its details, the person allowed to answer, and an expiry time.")
    d.node(100, 24, 620, 84, "Book table for 2, Saturday 19:30", ["Restaurant Bella · no deposit · cancel up to 2 hours before"], eyebrow="What the person is asked to approve", focal=True, prose=True)
    xs = row_x(4, 180, 24, 820)
    items = [("The details", ["shown, and sealed", "in a fingerprint"]), ("Who may answer", ["the owner of the", "money, on any device"]), ("Expires", ["at a set time;", "late answers are refused"]), ("Counted once", ["the first valid answer", "is the only answer"])]
    for x, (t, s) in zip(xs, items):
        d.arrow([(x + 90, 108), (x + 90, 152)])
        d.node(x, 152, 180, 92, t, s, prose=True)
    d.render()


def problem_answer():
    d = D("problem-answer", "ddpa", 820, 276, "Three problems and how Robotelos answers each", "Three problems with chat-based agents and how Robotelos answers each one.")
    d.eyebrow(190, 22, "The problem", "middle")
    d.eyebrow(630, 22, "How Robotelos answers", "middle")
    rows = [
        (("Work is lost when the conversation moves", "a phone call, a laptop, a dropped connection"), ("One conversation on every device", "each device resumes where it stopped")),
        (("\u201cOkay, go ahead\u201d is a vague yes", "the details may have changed since they were shown"), ("A yes is tied to one exact action", "if the details change, the yes no longer applies")),
        (("A retry can book twice", "nobody knows whether the first attempt went through"), ("Every request gets a receipt", "a retry with the same request changes nothing twice")),
    ]
    for i, (l, r) in enumerate(rows):
        y = 40 + i * 76
        d.node(20, y, 340, 60, l[0], [l[1]], prose=True)
        d.node(460, y, 340, 60, r[0], [r[1]], prose=True, focal=(i == 1))
        d.arrow([(360, y + 30), (460, y + 30)], kind="accent")
    d.render()


def story_arc():
    d = D("story-arc", "ddsa", 820, 136, "From a request to a record", "Five steps: ask, plan, approve, act, record.")
    xs = row_x(5, 120, 52, 820)
    steps = [("Ask", "state the goal"), ("Plan", "steps & fallbacks"), ("Approve", "one exact yes"), ("Act", "safe retries"), ("Record", "evidence kept")]
    for i, (x, (t, s)) in enumerate(zip(xs, steps)):
        d.node(x, 24, 120, 84, t, [s], eyebrow=f"0{i+1}", focal=(t == "Approve"), prose=True)
        if i < 4:
            d.arrow([(x + 120, 66), (xs[i + 1], 66)])
    d.render()


def approval_flow():
    d = D("approval-flow", "ddaf", 800, 332, "How an approval is decided", "An agent proposes an operation, the server opens an obligation, a responder answers, and the server checks the answer: accepted, stale, or rejected as expired.")
    xs = row_x(4, 172, 36, 800)
    top = [("Agent proposes", ["operation + arguments", "digest is computed"]), ("Obligation open", ["version \u00b7 digest", "expires_at"]), ("Responder answers", ["approve \u00b7 expected version", "+ request digest"]), ("Server checks", ["responder \u00b7 version", "expiry \u00b7 digest"])]
    for i, (x, (t, s)) in enumerate(zip(xs, top)):
        d.node(x, 28, 172, 84, t, s, eyebrow=f"{i+1}", focal=(i == 3))
        if i < 3:
            d.arrow([(x + 172, 70), (xs[i + 1], 70)])
    cx = xs[3] + 86
    outs = [(48, "ACCEPTED", ["first valid answer;", "agent resumes"], True), (300, "STALE", ["late or duplicate answer"], False), (552, "REJECTED", ["reason: expired"], False)]
    for x, t, s, f in outs:
        mid = x + 100
        d.arrow([(cx, 112), (cx, 164), (mid, 164), (mid, 196)], kind="accent" if f else "default")
        d.node(x, 196, 200, 64, t, s, focal=f)
    d.note(400, 304, "A digest mismatch or a non-responder is refused with an error instead.", size=10)
    d.render()


def command_flow():
    d = D("command-flow", "ddcf", 800, 336, "A command and its receipt", "A client sends a command, the server appends events and returns a receipt, and subscribers receive the new events as frames.")
    cx, sx, ux = 120, 400, 680
    for x, t in ((cx, "Client"), (sx, "Server"), (ux, "Subscriber")):
        d.node(x - 70, 16, 140, 44, t, focal=(t == "Server"))
        d.lifeline(x, 60, 316)
    d.msg(cx, sx, 108, "command \u00b7 submit_message")
    d.msg(sx, cx, 152, "receipt: ACCEPTED", ret=True)
    d.node(sx - 120, 176, 240, 40, "append events n+1\u2026n+k", focal=True, title_size=11)
    d.msg(sx, ux, 252, "frames after cursor n", kind="accent")
    d.msg(sx, cx, 292, "frames (same events)", ret=True)
    d.render()


def fanout():
    d = D("fanout", "ddfo", 800, 348, "One command, every client", "A phone sends a command. The server appends events to the journal, returns the receipt to the phone, and sends the events to every subscribed client, including the laptop.")
    d.node(20, 40, 160, 84, "Laptop", ["subscribed \u00b7 cursor 47"])
    d.node(20, 216, 160, 84, "Phone", ["subscribed \u00b7 sent c9"])
    d.node(340, 116, 200, 108, "Protocol server", ["checks the command", "appends events once", "fans out in order"], focal=True)
    d.node(600, 116, 180, 108, "Journal", ["\u2026 47 \u00b7 48 \u00b7 49", "one position each", "receipts stored too"])
    d.arrow([(180, 236), (250, 236), (250, 180), (340, 180)], label="command c9", lx=215, ly=228)
    d.arrow([(340, 204), (290, 204), (290, 276), (180, 276)], dashed=True, label="receipt ACCEPTED", lx=235, ly=268)
    d.arrow([(340, 148), (310, 148), (310, 82), (180, 82)], kind="accent", label="frames 48\u201349", lx=245, ly=76)
    d.arrow([(540, 170), (600, 170)], label="append", lx=570, ly=162)
    d.note(400, 332, "Both clients see events 48 and 49 in the same order. Only the phone received the receipt.", size=10)
    d.render()


def execution_states():
    d = D("execution-states", "ddes", 800, 372, "States of one operation", "An operation is authorized, dispatched and then succeeds. If the outcome is unknown it stays unknown until evidence resolves it.")
    d.eyebrow(30, 30, "Operation ledger")
    d.node(30, 150, 150, 56, "AUTHORIZED")
    d.node(280, 150, 170, 56, "DISPATCHING")
    d.node(600, 40, 180, 56, "SUCCEEDED")
    d.node(280, 262, 170, 56, "UNKNOWN", focal=True, dashed=True)
    d.node(600, 262, 180, 56, "FAILED")
    d.arrow([(180, 178), (280, 178)], label="intent committed", lx=230, ly=170)
    d.arrow([(450, 164), (520, 164), (520, 68), (600, 68)])
    d.label(512, 120, "result recorded", "end")
    d.arrow([(365, 206), (365, 262)])
    d.label(373, 238, "deadline passes \u00b7 not re-dispatched", "start")
    d.arrow([(450, 272), (560, 272), (560, 84), (600, 84)], kind="accent")
    d.label(568, 190, "evidence: applied", "start", accent=True)
    d.arrow([(450, 296), (600, 296)], label="evidence: not applied", lx=525, ly=292)
    d.arrow([(365, 318), (365, 346), (105, 346), (105, 206)], dashed=True)
    d.label(235, 350, "not applied \u00b7 retry-safe \u00b7 new key")
    d.render()


def gateway_topology():
    d = D("gateway-topology", "ddgt", 800, 356, "Gateway replicas share one database", "Two gateway replicas share one PostgreSQL database and wake each other with LISTEN and NOTIFY.")
    for x, t in ((20, "Gateway replica A"), (460, "Gateway replica B")):
        d.node(x, 40, 320, 124, t, ["HTTP \u00b7 SSE \u00b7 WebSocket \u00b7 gRPC", "agent workers \u00b7 turns under a lease"])
    d.node(140, 248, 520, 84, "PostgreSQL", ["robotelos_app \u00b7 row level security", "robotelos_worker \u00b7 claims turns across accounts"], focal=True)
    d.arrow([(340, 94), (460, 94)], kind="accent")
    d.arrow([(460, 110), (340, 110)], kind="accent")
    d.label(400, 84, "LISTEN / NOTIFY", accent=True)
    d.arrow([(180, 164), (180, 206), (300, 206), (300, 248)])
    d.arrow([(620, 164), (620, 206), (500, 206), (500, 248)])
    d.note(24, 350, "lease 30s \u00b7 up to 3 attempts per turn (defaults)", size=10, anchor="start")
    d.render()


def goal_to_tasks():
    d = D("goal-to-tasks", "ddgs", 800, 444, "From a goal to operations", "A user goal is split into sub-goals with success conditions. Each sub-goal is carried out by tasks, and each task calls operations.")
    d.node(170, 20, 460, 68, "Book a table at an Italian restaurant for 2 tomorrow", eyebrow="goal", focal=True)
    d.node(30, 128, 280, 68, "restaurant chosen", ["success: a table is selected and approved"], eyebrow="sub-goal", prose=True)
    d.node(490, 128, 280, 68, "booking confirmed", ["success: the restaurant confirms in writing"], eyebrow="sub-goal", prose=True)
    tasks = [(20, "search", "find candidates"), (180, "approval", "user picks one"), (560, "book table", "needs approval first")]
    for x, t, s in tasks:
        d.node(x, 236, 140, 68, t, [s], eyebrow="task", prose=True)
    ops = [(20, "search()", "one tool call"), (180, "askUser()", "one question"), (560, "book()", "one external action")]
    for x, t, s in ops:
        d.node(x, 340, 140, 60, t, [s], eyebrow="operation", prose=True)
        d.arrow([(x + 70, 304), (x + 70, 340)])
    d.arrow([(400, 88), (400, 108), (170, 108), (170, 128)])
    d.arrow([(400, 108), (630, 108), (630, 128)])
    d.arrow([(170, 196), (170, 216), (90, 216), (90, 236)])
    d.arrow([(170, 216), (250, 216), (250, 236)])
    d.arrow([(630, 196), (630, 236)])
    d.note(400, 420, "Each level answers one question: what should become true (goal), what has to be checked (sub-goal),", size=10)
    d.note(400, 436, "what work is done (task), and what single action runs (operation).", size=10)
    d.render()


def protocol_flow():
    d = D("protocol-flow", "ddpf", 800, 612, "A conversation, step by step", "Sequence of a RoboCoP conversation: initialize, create the conversation, subscribe, send a message, the agent asks for approval, the client answers, and the outcome is recorded.")
    C, S, T, A = 110, 330, 520, 700
    for x, t in ((C, "Client"), (S, "Server"), (T, "Store"), (A, "Agent")):
        d.node(x - 60, 12, 120, 40, t, focal=(t == "Server"))
        d.lifeline(x, 52, 596)
    d.msg(C, S, 96, "1 initialize")
    d.msg(S, C, 128, "version, limits, principal", ret=True)
    d.msg(C, S, 168, "2 command create_conversation")
    d.msg(S, C, 200, "receipt ACCEPTED", ret=True)
    d.msg(C, S, 240, "3 subscribe")
    d.msg(S, C, 272, "snapshot at the current cursor", ret=True)
    d.msg(C, S, 312, "4 command submit_message")
    d.msg(S, T, 340, "append message")
    d.msg(S, C, 372, "receipt ACCEPTED", ret=True)
    d.msg(S, A, 412, "5 Reply(history)")
    d.msg(A, S, 444, "turn: approval for run ls", ret=True)
    d.msg(S, T, 476, "6 obligation v1 open", kind="accent")
    d.msg(S, C, 508, "frames: message, obligation", ret=True)
    d.msg(C, S, 548, "7 answer_obligation v1 + digest", kind="accent")
    d.msg(S, A, 584, "Resume(approved)")
    d.render()


def reconnect_flow():
    d = D("reconnect-flow", "ddrf", 800, 532, "Resuming after a disconnect", "A client resumes from its cursor after a disconnect. If the cursor has expired, the server asks for a resnapshot, and the client subscribes again without a cursor.")
    C, S, J = 165, 500, 700
    for x, t in ((C, "Client"), (S, "Server"), (J, "Journal")):
        d.node(x - 60, 12, 120, 40, t, focal=(t == "Server"))
        d.lifeline(x, 52, 520)
    d.msg(C, S, 92, "A subscribe, cursor 47")
    d.msg(S, C, 124, "frames 48 to 50, up_to_date", ret=True)
    d.node(C - 150, 144, 300, 28, "B connection drops; subscriptions end", dashed=True, title_size=10)
    d.node(J - 90, 184, 180, 28, "turn finishes: 51 to 53", title_size=10)
    d.msg(C, S, 252, "C initialize, then subscribe cursor 50")
    d.msg(S, J, 284, "D is cursor 50 still served?")
    d.msg(J, S, 316, "no: the log was trimmed", ret=True)
    d.msg(S, C, 356, "push resnapshot_required, cursor_expired", kind="accent", ret=True)
    d.msg(C, S, 392, "E subscribe, no cursor")
    d.msg(S, C, 424, "snapshot at cursor 53", ret=True)
    d.node(C - 150, 440, 300, 28, "F discard the old view; apply the snapshot", title_size=10)
    d.msg(S, C, 500, "frames after 53 as they happen", ret=True)
    d.render()


def robotics_analogy():
    d = D("robotics-analogy", "ddra", 800, 340, "Mission, route and control loop", "A mission, a route and a control loop: the goal manager decides what should be true, the task planner works out the steps, and the behavior tree runs them and reacts when something changes.")
    xs = row_x(3, 224, 52, 800)
    cols = [
        ("mission control", "Goal manager", ["What should be true?", "When is it done?", "What comes first?"], ['Robot: \u201cdeliver the parcel', 'to floor 3 before 16:00\u201d']),
        ("route planner", "Task planner", ["Which steps, in which order?", "What depends on what?", "Which skills are needed?"], ['Robot: \u201clift, drive to the lift,', 'ride up, unload\u201d']),
        ("control loop", "Behavior tree", ["Runs each step", "Checks conditions every tick", "Switches to a fallback when blocked"], ['Robot: \u201cdoor locked? take', 'the stairs instead\u201d']),
    ]
    for i, (x, (ey, t, subs, q)) in enumerate(zip(xs, cols)):
        d.node(x, 24, 224, 172, t, subs, eyebrow=ey, prose=True, quote=q, focal=(i == 2))
        if i < 2:
            d.arrow([(x + 224, 110), (xs[i + 1], 110)])
    d.node(80, 244, 640, 36, "sensors and results: what actually happened", dashed=True, prose=True, title_size=11)
    d.arrow([(xs[2] + 112, 196), (xs[2] + 112, 244)])
    d.arrow([(xs[0] + 112, 244), (xs[0] + 112, 196)], dashed=True, kind="accent")
    d.note(400, 310, "A robot does not replan every second. It follows the plan, and changes the plan only when the world changes.", size=10, italic=True)
    d.render()



def ownership():
    d = D("ownership", "ddown", 820, 296, "Who owns what", "Robotelos owns durable identities and customer results; the execution host owns placement; the harness runs one agent step.")
    xs = row_x(3, 216, 56, 820)
    cols = [
        ("Robotelos", ["goals \u00b7 tasks \u00b7 executions", "authorization \u00b7 approvals", "effects \u00b7 ledger \u00b7 results"], ["records intent before", "external effects"], True),
        ("Execution host", ["actor hosting \u00b7 placement", "host lifecycle"], ["not a Robotelos execution identity", "e.g. Agent Substrate"], False),
        ("Harness", ["one agent run", "bounded steps \u00b7 per-run eval"], ["no authoritative tenant state"], False),
    ]
    for i, (x, (t, subs, q, f)) in enumerate(zip(xs, cols)):
        d.node(x, 28, 216, 188, t, subs, eyebrow="owns", quote=q, focal=f)
        if i < 2:
            d.arrow([(x + 216, 122), (xs[i + 1], 122)], kind="accent" if i == 0 else "default")
    d.note(410, 252, "Dispatch is durable in Robotelos before work leaves the control plane.", size=10)
    d.render()


def architecture():
    d = D("architecture", "ddarch", 760, 372, "The gateway path", "The gateway is the only entry point. A client command reaches the gateway, which appends events to PostgreSQL in one transaction and gives the agent actor only the turns it is given.")
    d.zone(252, 24, 484, 324, "Robotelos gateway")
    d.node(24, 148, 172, 88, "Clients", ["SDK \u00b7 console \u00b7 CLI", "RoboCoP \u00b7 MCP"])
    d.node(284, 136, 200, 112, "Gateway", ["HTTP \u00b7 WS \u00b7 gRPC", "one txn per conversation", "auth \u00b7 receipts \u00b7 fan-out"], focal=True)
    d.node(572, 56, 152, 84, "PostgreSQL", ["journal", "receipts \u00b7 RLS"], focal=True)
    d.node(572, 244, 152, 84, "Agent actor", ["reply \u00b7 resume", "harness"], dashed=True)
    d.arrow([(196, 192), (284, 192)], kind="link", label="command", lx=240, ly=184)
    d.arrow([(484, 160), (528, 160), (528, 98), (572, 98)], kind="accent", label="append", lx=550, ly=90)
    d.arrow([(484, 236), (528, 236), (528, 286), (572, 286)], dashed=True, label="turn", lx=550, ly=278)
    d.render()


def platform_overview():
    d = D("platform-overview", "ddplat", 1000, 388, "Robotelos platform overview", "Clients connect to the Control API and the gateway; the engine and PostgreSQL own durable state; execution hosts run agents.")
    d.zone(20, 28, 200, 300, "Clients")
    d.zone(240, 28, 520, 340, "Robotelos")
    d.zone(780, 28, 200, 160, "Data")
    d.zone(780, 208, 200, 160, "Execution")
    d.node(44, 100, 152, 68, "Surfaces", ["console \u00b7 cli \u00b7 mcp"])
    d.node(44, 196, 152, 68, "SDKs", ["go \u00b7 ts \u00b7 protocol"])
    d.node(276, 64, 160, 68, "Control API", ["catalog \u00b7 policy \u00b7 RLS"])
    d.node(276, 172, 240, 76, "Gateway", ["conversations \u00b7 approvals \u00b7 fan-out"], focal=True)
    d.node(276, 288, 160, 68, "Engine", ["runs \u00b7 ledger \u00b7 effects"])
    d.node(804, 72, 152, 76, "PostgreSQL", ["tenant-isolated state"], focal=True)
    d.node(804, 252, 152, 76, "Substrate host", ["agent actor", "not a Robotelos id"], dashed=True)
    d.arrow([(196, 116), (276, 116)], kind="link")
    d.arrow([(196, 224), (276, 224)], kind="link", label="RoboCoP", lx=236, ly=216)
    d.arrow([(436, 98), (804, 98)], label="catalog", lx=620, ly=90)
    d.arrow([(516, 212), (640, 212), (640, 126), (804, 126)], kind="accent", label="journal", lx=722, ly=118)
    d.arrow([(396, 248), (396, 288)], label="work", lx=396, ly=272)
    d.arrow([(436, 322), (804, 322)], dashed=True, label="dispatch", lx=620, ly=314)
    d.render()

# ---------------------------------------------------------------- new diagrams
def promotion_gate():
    d = D("promotion-gate", "ddpg", 820, 188, "How a change reaches production", "A developer requests production, a passing evaluation from the previous environment is required, a person other than the requester approves, and only then does production change.")
    xs = row_x(4, 172, 40, 820)
    items = [("You request", ["a rollout for prod", "waits as a promotion"]), ("Evidence", ["a passing evaluation", "in the previous", "environment"]), ("Approval", ["owner or maintainer", "never the requester", "1 to 5 approvals"]), ("Production changes", ["only through an", "approved promotion"])]
    for i, (x, (t, s)) in enumerate(zip(xs, items)):
        d.node(x, 24, 172, 92, t, s, eyebrow=f"{i+1}", focal=(i == 3))
        if i < 3:
            d.arrow([(x + 172, 70), (xs[i + 1], 70)], kind="accent" if i == 2 else "default")
    d.note(410, 150, "One rejection ends a waiting promotion. Every decision is in the audit trail.", size=10)
    d.note(410, 168, "Staging and the number of approvals are set per environment.", size=10)
    d.render()


def canary_steps():
    d = D("canary-steps", "ddcs", 820, 280, "How a canary moves", "A canary serves a rising share of new conversations with the candidate version. A step with a pause moves on by itself, a step without one waits for you, and the last step makes the candidate the stable version. Applying the stable version again aborts.")
    xs = row_x(4, 172, 40, 820)
    items = [("Step 1 \u00b7 5%", ["pause 10m,", "then moves on"], False), ("Step 2 \u00b7 25%", ["no pause: waits for", "robotelos advance"], False), ("Step 3 \u00b7 50%", ["optional match:", "internal callers only"], False), ("Stable", ["version 2 serves all;", "the canary is over"], True)]
    for i, (x, (t, s, f)) in enumerate(zip(xs, items)):
        d.node(x, 24, 172, 84, t, s, eyebrow="candidate serves" if i < 3 else None, focal=f)
        if i < 3:
            d.arrow([(x + 172, 66), (xs[i + 1], 66)])
    # abort: from the three steps to one node below
    for x in xs[:3]:
        d.zones.append(f'<line x1="{x+86}" y1="108" x2="{x+86}" y2="148" stroke="{MUTED}" stroke-width="1.2" stroke-dasharray="5 4"/>')
    d.zones.append(f'<line x1="{xs[0]+86}" y1="148" x2="{xs[2]+86}" y2="148" stroke="{MUTED}" stroke-width="1.2" stroke-dasharray="5 4"/>')
    d.arrow([(xs[1] + 86, 148), (xs[1] + 86, 176)], dashed=True)
    d.node(xs[1] - 36, 176, 244, 52, "Abort", ["apply version 1, no strategy"])
    d.note(410, 256, "A conversation keeps the version it started with. Version 1 serves everyone else throughout.", size=10)
    d.render()


def security_boundaries():
    d = D("security-boundaries", "ddsb", 820, 356, "Where Robotelos draws its security lines", "A client authenticates with a bearer token at the gateway. The gateway reads PostgreSQL as an application role bound by row level security, so accounts never share rows. A fleet agent dials out to the control plane and nothing connects into the cluster.")
    d.zone(200, 168, 372, 148, "PostgreSQL \u00b7 row level security")
    d.zone(612, 168, 204, 148, "Fleet cluster")
    d.node(20, 40, 140, 72, "Client", ["bearer token"])
    d.node(220, 40, 180, 72, "Gateway", ["authenticates every", "connection"], focal=True)
    d.node(216, 200, 164, 92, "Account A", ["rows of A only"], eyebrow="robotelos_app")
    d.node(392, 200, 164, 92, "Account B", ["rows of B only"], eyebrow="robotelos_app")
    d.node(640, 40, 164, 72, "Control plane", ["desired state"])
    d.node(632, 200, 164, 92, "Fleet agent", ["credential in its", "own cluster"])
    d.arrow([(160, 76), (220, 76)], kind="link", label="token", lx=190, ly=68)
    d.arrow([(310, 112), (310, 168)], label="app role", lx=310, ly=146)
    d.arrow([(714, 200), (714, 112)], kind="link", label="dials out", lx=714, ly=160)
    d.note(410, 340, "Accounts never share rows. A fleet never accepts inbound connections.", size=10)
    d.render()


if __name__ == "__main__":
    for fn in [agent_lifecycle, deployment_flow, fleet_sync_loop, server_roles, approval_anatomy, problem_answer, story_arc, approval_flow, command_flow, fanout, execution_states, gateway_topology, goal_to_tasks, protocol_flow, reconnect_flow, robotics_analogy, promotion_gate, canary_steps, security_boundaries, ownership, architecture, platform_overview]:
        fn()
    if errors:
        print("\n".join(errors))
        sys.exit(1)
    print("ok")
