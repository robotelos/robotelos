#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Writes the diagrams of the engineering blog (site/layouts/_partials/diagrams/*.html) with the
# same helpers and the same diagram-design profile as build-docs-diagrams.py: dark paper,
# hairline nodes, orthogonal connectors and one accent focal node per diagram.
#
#   python3 scripts/build-blog-diagrams.py   (on Windows: set PYTHONUTF8=1 so the files are written as UTF-8)
#
# Edit a diagram here and rerun, instead of editing the generated SVG. The script fails when a
# label does not fit its node.
import importlib.util, os, sys

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("docs_diagrams", os.path.join(HERE, "build-docs-diagrams.py"))
dd = importlib.util.module_from_spec(spec)
spec.loader.exec_module(dd)
D, row_x = dd.D, dd.row_x


def lost_reply():
    d = D("lost-reply", "ddlr", 800, 392, "One request, a lost reply",
          "The worker records its intent, sends the table request and the restaurant books the table. The reply is lost and the worker stops. The replacement worker finds a recorded request with no reply, so the outcome is unknown.")
    DB, W, R = 130, 400, 670
    for x, t in ((DB, "Database"), (W, "Worker"), (R, "Restaurant")):
        d.node(x - 70, 12, 140, 40, t, focal=(t == "Database"))
        d.lifeline(x, 52, 372)
    d.msg(W, DB, 92, "1 record intent T-17")
    d.msg(W, R, 132, "2 send request T-17")
    d.node(R - 90, 148, 180, 28, "3 the table is booked", title_size=10)
    d.msg(R, W, 208, "4 the reply is lost", kind="accent", ret=True)
    d.node(W - 90, 224, 180, 28, "5 the worker stops", dashed=True, title_size=10)
    d.node(130, 292, 540, 64, "A replacement worker finds a request with no reply",
           ["The outcome is UNKNOWN, not failed. Ask the restaurant about T-17."], focal=True, prose=True)
    d.arrow([(DB, 252), (DB, 292)], dashed=True)
    d.note(400, 380, "The restaurant lost nothing. Only the concierge did.", size=10, italic=True)
    d.render()


def three_records():
    d = D("three-records", "ddtr", 800, 360, "Three kinds of saved state",
          "A replacement worker rebuilds from three records: what was agreed, what was sent, and where the machinery is. It does not ask the model again.")
    xs = row_x(3, 224, 52, 800)
    cols = [
        ("goal state", "What you agreed", ["table for two at seven", "no deposit, Maria hears last", "changes when you do"], False),
        ("effect record", "What was sent", ["table request T-17", "outcome: UNKNOWN", "evidence that settled it"], True),
        ("execution state", "Where the work is", ["step, timers, lease", "which reply is awaited", "changes constantly"], False),
    ]
    for x, (ey, t, subs, f) in zip(xs, cols):
        d.node(x, 24, 224, 124, t, subs, eyebrow=ey, focal=f)
    d.node(280, 232, 240, 56, "Replacement worker", ["starts at 6:05 with nothing in memory"], prose=True)
    d.arrow([(400, 232), (400, 148)])
    d.arrow([(280, 260), (xs[0] + 112, 260), (xs[0] + 112, 148)])
    d.arrow([(520, 260), (xs[2] + 112, 260), (xs[2] + 112, 148)])
    d.note(400, 330, "It reads the saved records. It never asks the model to make the plan again.", size=10, italic=True)
    d.render()


def evidence_to_reply():
    d = D("evidence-to-reply", "ddev", 800, 336, "What the concierge can honestly say",
          "A request with no receipt starts as unknown. A matching receipt makes it applied, a still-processing reply makes it pending, a definitive refusal that covers every attempt makes it not applied, and anything else stays unknown.")
    d.node(20, 124, 190, 88, "No receipt yet", ["request sent, reply lost", "outcome unknown"], eyebrow="start", focal=True)
    rows = [
        ("APPLIED", "“Your table for two at seven is booked.”", "evidence: a matching final receipt"),
        ("PENDING", "“The restaurant is still processing it.”", "evidence: the provider says it is working"),
        ("NOT_APPLIED", "“No table was made. I can offer another.”", "evidence: closure covering every attempt"),
        ("UNKNOWN", "“I'm checking. Nothing else is booked.”", "no evidence: nothing found, or no lookup"),
    ]
    ys = [16, 94, 172, 250]
    for y, (code, say, ev) in zip(ys, rows):
        d.node(330, y, 450, 66, say, [ev], eyebrow=code, focal=(code == "UNKNOWN"), dashed=(code == "UNKNOWN"), title_size=11)
        d.arrow([(210, 168), (270, 168), (270, y + 33), (330, y + 33)], kind=("accent" if code != "UNKNOWN" else "default"), dashed=(code == "UNKNOWN"))
    d.note(400, 326, "“Not found” is not evidence. It may mean the request has not arrived yet.", size=10, italic=True)
    d.render()


def resend_decision():
    d = D("resend-decision", "ddrd", 800, 324, "Whether to resend after a lost reply",
          "After a request goes unanswered, the provider's contract decides what to do. If it honors operation keys, resend with the same key. If it has a reliable lookup, look first. If it offers neither, do not resend.")
    d.node(20, 112, 150, 72, "No reply", ["for request T-17"], focal=True)
    rows = [
        ("Honors keys", "same key = same result", "Resend, same key", "read the stored result"),
        ("Reliable lookup", "sees every earlier attempt", "Look first", "resend only if absent"),
        ("Neither", "no key, no safe lookup", "Do not resend", "wait, then ask the person"),
    ]
    ys = [20, 112, 204]
    for y, (t, s, rt, rs) in zip(ys, rows):
        d.node(250, y, 230, 68, t, [s], eyebrow="provider", title_size=12)
        d.node(560, y, 220, 68, rt, [rs], eyebrow="then", focal=(rt == "Do not resend"))
        d.arrow([(480, y + 34), (560, y + 34)])
        d.arrow([(170, 148), (210, 148), (210, y + 34), (250, y + 34)])
    d.note(400, 308, "A request still on its way can arrive just after a lookup reports it absent.", size=10, italic=True)
    d.render()


def compensation_order():
    d = D("compensation-order", "ddco", 800, 292, "Order steps by how far they can be undone",
          "A quote has nothing to offset. A taxi and a table can usually be cancelled, perhaps for a fee. A message to Maria cannot be taken back, so it waits for the table receipt and goes last.")
    xs = row_x(4, 164, 40, 800)
    items = [
        ("read-only", "Quote or lookup", ["nothing to offset"], False),
        ("reversible", "Taxi booking", ["cancel, fee possible"], False),
        ("reversible", "Table booking", ["cancel, fee possible"], False),
        ("irreversible", "Message to Maria", ["cannot be taken back"], True),
    ]
    for i, (x, (ey, t, s, f)) in enumerate(zip(xs, items)):
        d.node(x, 28, 164, 84, t, s, eyebrow=ey, focal=f)
        if i < 3:
            d.arrow([(x + 164, 70), (xs[i + 1], 70)])
    d.node(xs[3], 168, 164, 52, "Waits for receipt", dashed=True, title_size=11)
    d.arrow([(xs[3] + 82, 168), (xs[3] + 82, 112)], kind="accent")
    d.note(xs[0] + 82, 190, "Cancelling is a new action:", size=10, anchor="start")
    d.note(xs[0] + 82, 206, "its own permission, key and evidence.", size=10, anchor="start")
    d.note(400, 268, "Put the steps nobody can take back after the steps that might still fail.", size=10, italic=True)
    d.render()


def fencing_sequence():
    d = D("fencing-sequence", "ddfs", 800, 456, "Fencing off a stalled worker",
          "A worker stalls and its lease runs out. A new worker claims the work with a higher epoch. When the old worker wakes and tries to write with its old epoch, the database refuses the write and nothing is sent.")
    O, DB, N = 110, 400, 690
    for x, t in ((O, "Old worker"), (DB, "Database"), (N, "New worker")):
        d.node(x - 60, 12, 120, 40, t, focal=(t == "Database"))
        d.lifeline(x, 52, 436)
    d.msg(O, DB, 88, "claim work, epoch 1")
    d.node(O - 100, 104, 200, 28, "stalls, holding a decision", dashed=True, title_size=10)
    d.node(DB - 80, 150, 160, 28, "the lease runs out", title_size=10)
    d.msg(N, DB, 214, "claim work, epoch 2", kind="accent")
    d.msg(N, DB, 254, "commit: German instead")
    d.node(O - 100, 280, 200, 28, "wakes, still holds its decision", dashed=True, title_size=10)
    d.msg(O, DB, 340, "write: request sent, epoch 1", kind="accent")
    d.msg(DB, O, 376, "refused: epoch 1 is stale", kind="accent", ret=True)
    d.node(DB - 150, 390, 300, 46, "Nothing is sent", ["a stale worker cannot commit"], prose=True, focal=True)
    d.render()


def propose_then_admit():
    d = D("propose-then-admit", "ddpa", 800, 292, "The model proposes, code decides",
          "A person speaks. The model proposes a structured request with sources. Validators check it in code. Admission checks permission, approved terms and versions. Only then is an effect sent under its operation key. A failed check pauses the work for a person.")
    xs = row_x(5, 132, 30, 800)
    items = [
        ("speaks", "Person", ["“a table at seven”"], False),
        ("interprets", "Model", ["structured request", "values + sources"], False),
        ("checks", "Validators", ["dates, times, rules", "checked in code"], False),
        ("decides", "Admission", ["permission, terms", "versions, approval"], True),
        ("acts", "Effect", ["sent once under", "its operation key"], False),
    ]
    for i, (x, (ey, t, s, f)) in enumerate(zip(xs, items)):
        d.node(x, 24, 132, 84, t, s, eyebrow=ey, focal=f)
        if i < 4:
            d.arrow([(x + 132, 66), (xs[i + 1], 66)])
    d.node(xs[1], 156, 132, 64, "Saved proposal", ["recovery reads it"], dashed=True, title_size=11)
    d.arrow([(xs[1] + 66, 108), (xs[1] + 66, 156)], dashed=True)
    d.node(xs[3] - 20, 156, 172, 64, "Pause for a person", ["the reason is recorded"], dashed=True, title_size=11)
    d.arrow([(xs[3] + 66, 108), (xs[3] + 66, 156)], dashed=True)
    d.note(400, 264, "The model interprets the request. Code decides what is allowed to happen.", size=10, italic=True)
    d.render()


def durability_rungs():
    d = D("durability-rungs", "dddr", 800, 268, "How much durability a request needs",
          "Three rungs: a status row with an outbox, current records with an event history, and a workflow engine. Each covers a failure the rung below leaves open. Use the lowest rung that covers the request.")
    xs = row_x(3, 232, 44, 800)
    rungs = [
        ("rung 1", "Status row + outbox", ["covers: request recorded", "and sent after a crash", "open: order of events,", "waits and timers"], False),
        ("rung 2", "Records + event history", ["covers: order of decisions,", "rebuilt state, saved proposals", "open: waits and recovery", "are code you write"], True),
        ("rung 3", "Workflow engine", ["covers: tested timers,", "retries and progress", "open: versioning of live", "work; one more system"], False),
    ]
    for i, (x, (ey, t, s, f)) in enumerate(zip(xs, rungs)):
        d.node(x, 24, 232, 132, t, s, eyebrow=ey, focal=f)
        if i < 2:
            d.arrow([(x + 232, 90), (xs[i + 1], 90)])
    d.note(xs[0] + 116, 190, "one booking, one effect", size=10)
    d.note(xs[1] + 116, 190, "a dinner with waits and changes", size=10)
    d.note(xs[2] + 116, 190, "when you would rather buy it", size=10)
    d.note(400, 248, "Use the lowest rung that covers the failures of the request.", size=10, italic=True)
    d.render()


if __name__ == "__main__":
    for fn in [lost_reply, three_records, evidence_to_reply, resend_decision, compensation_order, fencing_sequence, propose_then_admit, durability_rungs]:
        fn()
    if dd.errors:
        print("\n".join(dd.errors))
        sys.exit(1)
    # Write LF line endings and UTF-8 on every platform, like the committed diagrams.
    for fn in [lost_reply, three_records, evidence_to_reply, resend_decision, compensation_order, fencing_sequence, propose_then_admit, durability_rungs]:
        path = os.path.join(dd.OUT, fn.__name__.replace("_", "-") + ".html")
        with open(path, encoding="utf-8", newline="") as f:
            text = f.read().replace("\r\n", "\n")
        with open(path, "w", encoding="utf-8", newline="\n") as f:
            f.write(text)
    print("ok")
