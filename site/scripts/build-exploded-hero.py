#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
"""Writes layouts/_partials/diagrams/exploded-robotelos.html.

An exploded axonometric of Robotelos as one object, after the grammar in
https://github.com/cathrynlavery/diagram-design (MIT): 2:1 dimetric, one vertical
explode axis, equal gaps, shaded faces, one focal part, one label column.

Run from site/: python3 scripts/build-exploded-hero.py
"""
import math
from pathlib import Path

OUT = Path(__file__).resolve().parent.parent / "layouts/_partials/diagrams/exploded-robotelos.html"

PAPER2 = "#171D32"
TOP = "#262C42"
RIGHT = "#10152A"
STROKE = "#A8B3CB"
INNER = "rgba(168,179,203,0.45)"
DETAIL = "rgba(168,179,203,0.55)"
ACCENT = "#A5B4FC"
ACCENT_TOP = "#2E3363"
ACCENT_LEFT = "#1F2347"
INK = "#FFFFFF"
MUTED = "#B5BED2"

W = D = 200
GAP = 140
OX, OY = 300, 460

# Bottom to top: key, name, sublabel, thickness, focal. The three focal layers are Robotelos itself.
DESC = {
    "infra": ("Runs on the PostgreSQL and", "Kubernetes you already operate."),
    "engine": ("Records each call before it is", "sent; unknown outcomes are checked."),
    "goals": ("The model proposes, code checks,", "a Behavior Tree runs the steps."),
    "gateway": ("One numbered stream that every", "client follows and can resume."),
    "clients": ("Web, mobile, voice and agents", "all show the same shared state."),
}

PARTS = [
    ("infra", "Your infrastructure", "POSTGRESQL · KUBERNETES · YOUR CLOUD", 20, False),
    ("engine", "Durable engine", "RECORDED BEFORE IT IS SENT", 16, True),
    ("goals", "Goals and tasks", "PLANS CHECKED BEFORE THEY ACT", 14, True),
    ("gateway", "Conversation gateway", "ONE STREAM FOR EVERY CLIENT", 14, True),
    ("clients", "Clients", "WEB · MOBILE · VOICE · AGENTS", 12, False),
]


def iso(x, y, z):
    return OX + x - y, OY + (x + y) / 2 - z


def pts(*p):
    return " ".join(f"{a:g},{b:g}" for a, b in (iso(*q) for q in p))


def prism(x0, y0, x1, y1, z, t, top, left, right, stroke, sw, role=""):
    zt = z + t
    r = f' data-role="{role}"' if role else ""
    return (
        f'<polygon points="{pts((x0, y1, z), (x1, y1, z), (x1, y1, zt), (x0, y1, zt))}" fill="{left}"/>'
        f'<polygon points="{pts((x1, y0, z), (x1, y1, z), (x1, y1, zt), (x1, y0, zt))}" fill="{right}"/>'
        f'<polygon points="{pts((x0, y0, zt), (x1, y0, zt), (x1, y1, zt), (x0, y1, zt))}" fill="{top}"/>'
        f'<path{r} d="M{pts((x0, y0, zt)).replace(",", " ")} L{pts((x1, y0, zt)).replace(",", " ")} '
        f'L{pts((x1, y1, z)).replace(",", " ")} L{pts((x0, y1, z)).replace(",", " ")} '
        f'L{pts((x0, y1, zt)).replace(",", " ")} Z" fill="none" stroke="{stroke}" stroke-width="{sw}" stroke-linejoin="round"/>'
        f'<path d="M{pts((x0, y1, zt)).replace(",", " ")} L{pts((x1, y1, zt)).replace(",", " ")} '
        f'L{pts((x1, y0, zt)).replace(",", " ")} M{pts((x1, y1, zt)).replace(",", " ")} '
        f'L{pts((x1, y1, z)).replace(",", " ")}" fill="none" stroke="{INNER}" stroke-width="0.8"/>'
    )


def line(a, b, stroke=DETAIL, sw=0.8, dash=""):
    (x1, y1), (x2, y2) = iso(*a), iso(*b)
    d = f' stroke-dasharray="{dash}"' if dash else ""
    return f'<line x1="{x1:g}" y1="{y1:g}" x2="{x2:g}" y2="{y2:g}" stroke="{stroke}" stroke-width="{sw}"{d}/>'


def face(x0, y0, x1, y1, z, fill, stroke=DETAIL):
    return f'<polygon points="{pts((x0, y0, z), (x1, y0, z), (x1, y1, z), (x0, y1, z))}" fill="{fill}" stroke="{stroke}" stroke-width="0.8"/>'


def vpanel(x0, x1, y, z0, z1, fill, stroke=INNER, sw=0.8):
    """Upright panel in the x-z plane, facing the viewer's left."""
    return f'<polygon points="{pts((x0, y, z0), (x1, y, z0), (x1, y, z1), (x0, y, z1))}" fill="{fill}" stroke="{stroke}" stroke-width="{sw}" stroke-linejoin="round"/>'


def ellipse(cx, cy, z, r, a0=0.0, a1=2 * math.pi, n=32):
    return [(cx + r * math.cos(a0 + (a1 - a0) * k / n), cy + r * math.sin(a0 + (a1 - a0) * k / n), z) for k in range(n + 1)]


def cylinder(cx, cy, z, r, h, top=TOP, side=PAPER2, stroke=INNER):
    # The silhouette's front half runs from -45 to 135 degrees in the 2:1 projection.
    front = ellipse(cx, cy, z, r, -math.pi / 4, 3 * math.pi / 4)
    back_top = ellipse(cx, cy, z + h, r, -math.pi / 4, 3 * math.pi / 4)[::-1]
    return (
        f'<polygon points="{pts(*(front + back_top))}" fill="{side}" stroke="{stroke}" stroke-width="0.8" stroke-linejoin="round"/>'
        f'<polygon points="{pts(*ellipse(cx, cy, z + h, r))}" fill="{top}" stroke="{stroke}" stroke-width="0.8"/>'
    )


def chip(x, y, z, s, fill, stroke):
    return face(x, y, x + s, y + s, z, fill, stroke)


def detail(key, zt, focal):
    out = []
    # The layer above covers the back of this one (x + y below about 120), so detail sits toward the front.
    if key == "infra":
        out.append(face(10, 10, 190, 190, zt, "none", "rgba(168,179,203,0.35)").replace('stroke-width="0.8"', 'stroke-width="0.8" stroke-dasharray="4,3"'))
        # Kubernetes nodes, each running pods.
        for i, j in [(0, 0), (1, 0), (0, 1), (1, 1)]:
            x, y = 116 + i * 38, 36 + j * 38
            out.append(prism(x, y, x + 30, y + 30, zt, 10, TOP, PAPER2, RIGHT, INNER, 0.8))
            for pi, pj in [(0, 0), (1, 0), (0, 1)]:
                px, py = x + 5 + pi * 11, y + 5 + pj * 11
                out.append(prism(px, py, px + 8, py + 8, zt + 10, 6, "#323A56", PAPER2, RIGHT, INNER, 0.6))
        # Racks along the front-left edge.
        for k in range(2):
            x = 20 + k * 48
            out.append(prism(x, 140, x + 40, 180, zt, 18, TOP, PAPER2, RIGHT, INNER, 0.8))
            for u in (5, 10, 15):
                out.append(line((x + 4, 180, zt + u), (x + 36, 180, zt + u), DETAIL, 0.6))
            ledx, ledy = iso(x + 34, 180, zt + 13)
            out.append(f'<circle cx="{ledx:g}" cy="{ledy:g}" r="1.3" fill="#14B8A6"/>')
        # PostgreSQL: a stack of three disks at the front corner.
        for k in range(3):
            out.append(cylinder(150, 150, zt + k * 9, 22, 7))
    elif key == "engine":
        out.append(face(18, 18, 182, 182, zt, "#1B1F45", ACCENT))
        # The operation ledger: committed entries, then one awaiting its outcome.
        for k in range(5):
            y = 72 + k * 20
            last = k == 4
            sq = chip(56, y - 5, zt, 10, "none" if last else ACCENT, ACCENT)
            if last:
                sq = sq.replace('stroke-width="0.8"', 'stroke-width="0.8" stroke-dasharray="2,2"')
            out.append(sq)
            out.append(line((76, y, zt), (140 if not last else 108, y, zt), ACCENT, 1.3))
            out.append(line((150, y, zt), (172, y, zt), "rgba(165,180,252,0.5)", 1.3))
        # The write-ahead log grows toward the front edge; the newest block is lifted.
        for k in range(6):
            x = 30 + k * 24
            h = 10 if k == 5 else 6
            out.append(prism(x, 164, x + 18, 178, zt, h, "#3A3F7A" if k == 5 else ACCENT_TOP, ACCENT_LEFT, RIGHT, ACCENT, 0.7))
    elif key == "goals":
        # A goal with a flag, three tasks in front of it and a check on every branch.
        gx, gy = 140, 56
        out.append(prism(gx, gy, gx + 36, gy + 36, zt, 14, TOP, PAPER2, RIGHT, STROKE, 0.9))
        fx, fy = gx + 18, gy + 18
        out.append(line((fx, fy, zt + 14), (fx, fy, zt + 44), STROKE, 1.1))
        out.append(vpanel(fx, fx + 18, fy, zt + 34, zt + 44, "#3A4160", STROKE))
        tasks = [(20, 140), (68, 140), (116, 140)]
        out.append(line((fx, gy + 36, zt), (fx, 124, zt)))
        out.append(line((36, 124, zt), (fx, 124, zt)))
        for tx, ty in tasks:
            out.append(line((tx + 16, 124, zt), (tx + 16, ty, zt)))
            out.append(chip(tx + 12, 126, zt, 8, "#14B8A6", "#14B8A6"))
        for tx, ty in tasks:
            out.append(prism(tx, ty, tx + 32, ty + 32, zt, 8, TOP, PAPER2, RIGHT, INNER, 0.8))
        for k in range(3):
            sx = 70 + k * 10
            out.append(prism(sx, 180, sx + 7, 187, zt, 4, "#323A56", PAPER2, RIGHT, INNER, 0.6))
    elif key == "gateway":
        # Four client streams fan into one ordered conversation.
        for a, b in [((100, 8), (100, 80)), ((192, 100), (120, 100)), ((100, 192), (100, 120)), ((8, 100), (80, 100))]:
            out.append(line((*a, zt), (*b, zt), DETAIL, 1.1))
        for x, y in [(100, 30), (100, 54), (150, 100), (172, 100), (100, 146), (100, 170), (28, 100), (52, 100)]:
            out.append(prism(x - 4, y - 4, x + 4, y + 4, zt, 5, "#3A4160", PAPER2, RIGHT, STROKE, 0.6))
        out.append(cylinder(100, 100, zt, 20, 8, "#2E3552", PAPER2, STROKE))
        out.append(cylinder(100, 100, zt + 8, 12, 4, "#3A4160", PAPER2, STROKE))
    elif key == "clients":
        # Laptop: base and an upright screen with a conversation on it.
        out.append(prism(20, 34, 96, 86, zt, 3, TOP, PAPER2, RIGHT, INNER, 0.8))
        out.append(vpanel(20, 96, 34, zt + 3, zt + 52, "#1B2038", STROKE, 1))
        out.append(vpanel(26, 90, 34, zt + 8, zt + 47, "#0B1020", INNER))
        for k, (x0, x1) in enumerate([(32, 70), (48, 84), (32, 62)]):
            out.append(line((x0, 34, zt + 40 - k * 9), (x1, 34, zt + 40 - k * 9), DETAIL, 1.2))
        # Phone, upright.
        out.append(vpanel(122, 146, 96, zt, zt + 44, "#1B2038", STROKE, 1))
        out.append(vpanel(125, 143, 96, zt + 5, zt + 39, "#0B1020", INNER))
        for k in range(3):
            out.append(line((128, 96, zt + 32 - k * 8), (140 - k * 3, 96, zt + 32 - k * 8), DETAIL, 1))
        # Voice: a waveform of bars.
        for k, h in enumerate([6, 14, 22, 12, 18, 8, 4]):
            x = 26 + k * 10
            out.append(prism(x, 150, x + 5, 156, zt, h, "#3A4160", PAPER2, RIGHT, INNER, 0.6))
        # Another agent: a terminal block.
        out.append(prism(126, 136, 176, 180, zt, 12, TOP, PAPER2, RIGHT, STROKE, 0.8))
        out.append(line((136, 150, zt + 12), (146, 156, zt + 12), STROKE, 1.2))
        out.append(line((146, 156, zt + 12), (136, 162, zt + 12), STROKE, 1.2))
        out.append(line((150, 166, zt + 12), (164, 166, zt + 12), STROKE, 1.2))
    return "".join(out)


def build():
    zs, closed, z, cz = [], [], 0, 0
    for _, _, _, t, _ in PARTS:
        zs.append(z)
        closed.append(cz)
        z += GAP
        cz += t
    label_x = OX + W + 72
    body = []

    top_z = zs[-1]
    for x, y in [(0, D), (W, 0)]:
        body.append(line((x, y, 0), (x, y, top_z), "rgba(168,179,203,0.30)", 0.8, "4,3").replace("<line", '<line data-role="trace"'))

    n = len(PARTS)
    for i, (key, name, sub, t, focal) in enumerate(PARTS):
        z0 = zs[i]
        lift = z0 - closed[i]
        if focal:
            top, left, right, stroke = ACCENT_TOP, ACCENT_LEFT, RIGHT, ACCENT
        else:
            top, left, right, stroke = TOP, PAPER2, RIGHT, STROKE
        _, ly = iso(W, 0, z0 + t / 2)
        rx = OX + W
        accent = ACCENT if focal else "rgba(168,179,203,0.40)"
        label = (
            f'<g class="xp-label" data-role="label">'
            f'<circle cx="{rx:g}" cy="{ly:g}" r="2" fill="{ACCENT if focal else STROKE}"/>'
            f'<line data-role="leader" x1="{rx + 6:g}" y1="{ly:g}" x2="{label_x - 12:g}" y2="{ly:g}" stroke="{accent}" stroke-width="0.8"/>'
            f'<text data-role="name" x="{label_x}" y="{ly - 4:g}" fill="{INK}" font-size="21" font-weight="600">{name}</text>'
            f'<text x="{label_x}" y="{ly + 17:g}" fill="{ACCENT if focal else MUTED}" class="xp-mono" font-size="12" letter-spacing="0.03em">{sub}</text>'
            f'<text class="xp-desc" x="{label_x}" y="{ly + 38:g}" fill="{INK}" font-size="13.5">{DESC[key][0]}</text>'
            f'<text class="xp-desc" x="{label_x}" y="{ly + 56:g}" fill="{INK}" font-size="13.5">{DESC[key][1]}</text>'
            f"</g>"
        )
        body.append(
            f'<g class="xp-part" data-part="{key}" data-name="{name}" data-rect="0 0 {W} {D} 0" data-z="{z0}" data-t="{t}" '
            f'tabindex="0" data-level="{i}"{" data-focal" if focal else ""} data-closed-z="{closed[i]}" style="--lift:{lift}px;--step:{n - 1 - i}">'
            f"{prism(0, 0, W, D, z0, t, top, left, right, stroke, 1.2, 'silhouette')}{detail(key, z0 + t, focal)}{label}</g>"
        )

    # One bracket groups the three layers Robotelos provides.
    focal_ys = [iso(W, 0, zs[i] + PARTS[i][3] / 2)[1] for i, part in enumerate(PARTS) if part[4]]
    bx = label_x + 246
    by0, by1 = min(focal_ys) - 24, max(focal_ys) + 26
    mid = (by0 + by1) / 2
    body.append(
        f'<g class="xp-bracket" data-role="bracket">'
        f'<path d="M{bx - 8:g} {by0:g} L{bx:g} {by0:g} L{bx:g} {by1:g} L{bx - 8:g} {by1:g}" fill="none" stroke="{ACCENT}" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"/>'
        f'<text x="{bx + 20:g}" y="{mid:g}" transform="rotate(90 {bx + 20:g} {mid:g})" text-anchor="middle" fill="{ACCENT}" class="xp-mono" font-size="13" font-weight="600" letter-spacing="0.2em">PROVIDED BY ROBOTELOS</text>'
        f"</g>"
    )

    x_min = OX - D - 24
    x_max = label_x + 300 + 36
    y_top = iso(0, 0, top_z + PARTS[-1][3])[1] - 32
    y_bot = iso(W, D, 0)[1] + 24
    vb = f"{x_min:g} {y_top:g} {x_max - x_min:g} {y_bot - y_top:g}"
    svg = (
        f'<svg class="xp" viewBox="{vb}" xmlns="http://www.w3.org/2000/svg" role="img" '
        f'aria-labelledby="xp-robotelos-title xp-robotelos-desc">'
        f'<title id="xp-robotelos-title">Robotelos, taken apart</title>'
        f'<desc id="xp-robotelos-desc">Five layers, from your infrastructure at the bottom to the clients at the top. Robotelos provides the three in the middle: '
        f"the durable engine, the goals and tasks layer and the conversation gateway.</desc>"
        + "".join(body)
        + "</svg>"
    )
    header = (
        "{{- /*\nSPDX-FileCopyrightText: 2026 Robotelos contributors\nSPDX-License-Identifier: Apache-2.0\n\n"
        "Generated by scripts/build-exploded-hero.py. Edit the script, not this file.\n*/ -}}\n"
    )
    OUT.write_text(header + svg + "\n", encoding="utf-8")
    print(f"wrote {OUT} viewBox={vb}")


if __name__ == "__main__":
    build()
