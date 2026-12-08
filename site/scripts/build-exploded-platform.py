#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
"""Regenerate layouts/_partials/diagrams/exploded-platform.html (diagram-design type-exploded)."""

import html

from pathlib import Path

def iso(x, y, z, ox, oy):
    return ox + x - y, oy + (x + y) / 2 - z

def slab(x0, y0, x1, y1, z, t, ox, oy):
    coords = [(x0, y0), (x1, y0), (x1, y1), (x0, y1)]

    def pz(zl):
        return {f"v{i}": iso(x, y, zl, ox, oy) for i, (x, y) in enumerate(coords)}

    b, top = pz(z), pz(z + t)
    b00, b10, b11, b01 = b["v0"], b["v1"], b["v2"], b["v3"]
    t00, t10, t11, t01 = top["v0"], top["v1"], top["v2"], top["v3"]
    return {
        "top": f"M {t00[0]:.2f} {t00[1]:.2f} L {t10[0]:.2f} {t10[1]:.2f} L {t11[0]:.2f} {t11[1]:.2f} L {t01[0]:.2f} {t01[1]:.2f} Z",
        "left": f"M {b00[0]:.2f} {b00[1]:.2f} L {b10[0]:.2f} {b10[1]:.2f} L {t10[0]:.2f} {t10[1]:.2f} L {t00[0]:.2f} {t00[1]:.2f} Z",
        "right": f"M {b10[0]:.2f} {b10[1]:.2f} L {b11[0]:.2f} {b11[1]:.2f} L {t11[0]:.2f} {t11[1]:.2f} L {t10[0]:.2f} {t10[1]:.2f} Z",
        "front": f"M {b10[0]:.2f} {b10[1]:.2f} L {b01[0]:.2f} {b01[1]:.2f} L {t01[0]:.2f} {t01[1]:.2f} L {t10[0]:.2f} {t10[1]:.2f} Z",
        "sil": f"M {b00[0]:.2f} {b00[1]:.2f} L {b10[0]:.2f} {b10[1]:.2f} L {b11[0]:.2f} {b11[1]:.2f} L {b01[0]:.2f} {b01[1]:.2f} Z",
        "rim": f"M {b10[0]:.2f} {b10[1]:.2f} L {b11[0]:.2f} {b11[1]:.2f} L {t11[0]:.2f} {t11[1]:.2f} L {t10[0]:.2f} {t10[1]:.2f}",
        "ly": (b10[1] + t10[1]) / 2,
        "dot": (b11[0], (b11[1] + t11[1]) / 2),
        "tl": b00[0],
        "tr": b11[0],
    }


def main() -> None:
    ox, oy = 320, 632
    w, d, t, gap = 200, 120, 16, 84
    parts = [
        ("k8s", "Kubernetes", "fleet · substrate hosts"),
        ("control", "Control plane", "definitions · policy · OIDC"),
        ("data", "Data plane", "gateway · engine · PostgreSQL"),
        ("agents", "Agents & surfaces", "runs · conversations · tools"),
    ]
    focal = "data"
    body: list[str] = []
    trace_l = trace_r = trace_y0 = trace_y1 = 0.0
    for i, (key, name, sub) in enumerate(parts):
        z = i * (t + gap)
        g = slab(0, 0, w, d, z, t, ox, oy)
        is_f = key == focal
        if i == 0:
            trace_l, trace_r = g["tl"], g["tr"]
            trace_y0 = iso(0, d, z, ox, oy)[1]
            trace_y1 = iso(0, d, z + 3 * (t + gap) + t, ox, oy)[1]
        stroke = "#22d3ee" if is_f else "#fafafa"
        top_f = "rgba(6,182,212,0.20)" if is_f else "rgba(250,250,250,0.09)"
        left_f = "rgba(6,182,212,0.14)" if is_f else "rgba(250,250,250,0.05)"
        right_f = "rgba(6,182,212,0.10)" if is_f else "rgba(23,23,23,0.55)"
        rim_c = "rgba(34,211,238,0.65)" if is_f else "rgba(250,250,250,0.40)"
        dot_f = "#22d3ee" if is_f else "#a1a1aa"
        sub_f = "#67e8f9" if is_f else "#a1a1aa"
        lead_c = "rgba(34,211,238,0.55)" if is_f else "rgba(250,250,250,0.35)"
        dot_x, dot_y = g["dot"]
        lx = 560
        ly = g["ly"]
        name_attr = html.escape(name, quote=True)
        name_text = html.escape(name, quote=False)
        body.append(f'  <g data-part="{key}" data-name="{name_attr}" data-z="{z}"{" data-focal" if is_f else ""}>')
        body.append(f'    <path d="{g["left"]}" fill="{left_f}"/>')
        body.append(f'    <path d="{g["right"]}" fill="{right_f}"/>')
        body.append(f'    <path d="{g["front"]}" fill="rgba(250,250,250,0.03)"/>')
        body.append(f'    <path d="{g["top"]}" fill="{top_f}"/>')
        body.append(f'    <path d="{g["rim"]}" fill="none" stroke="{rim_c}" stroke-width="0.8"/>')
        body.append(f'    <path d="{g["sil"]}" fill="none" stroke="{stroke}" stroke-width="1.15" stroke-linejoin="round"/>')
        if key == "k8s":
            cx, cy = iso(100, 58, z + t, ox, oy)
            body.append(
                f'    <text x="{cx:.1f}" y="{cy + 3:.1f}" text-anchor="middle" fill="#71717a" '
                f'font-size="9" font-family="ui-monospace,monospace">nodes</text>'
            )
        if key == "control":
            for j in range(3):
                px, py = iso(45 + j * 48, 42, z + t, ox, oy)
                body.append(
                    f'    <rect x="{px - 14:.1f}" y="{py - 3:.1f}" width="28" height="7" rx="2" '
                    f'fill="rgba(250,250,250,0.10)" stroke="rgba(250,250,250,0.22)" stroke-width="0.5"/>'
                )
        if key == "data":
            px, py = iso(100, 58, z + t, ox, oy)
            body.append(
                f'    <ellipse cx="{px:.1f}" cy="{py:.1f}" rx="30" ry="11" '
                f'fill="rgba(6,182,212,0.22)" stroke="#22d3ee" stroke-width="0.9"/>'
            )
        if key == "agents":
            for j, lab in enumerate(["goals", "RoboCoP", "MCP"]):
                px, py = iso(42 + j * 52, 45, z + t, ox, oy)
                body.append(
                    f'    <text x="{px:.1f}" y="{py + 3:.1f}" text-anchor="middle" fill="#71717a" '
                    f'font-size="8" font-family="ui-monospace,monospace">{lab}</text>'
                )
        body.append("    <g data-role=\"label\">")
        body.append(
            f'      <line data-role="leader" x1="{dot_x + 6:.2f}" y1="{dot_y:.2f}" x2="{lx - 12:.2f}" '
            f'y2="{ly:.2f}" stroke="{lead_c}" stroke-width="0.8"/>'
        )
        body.append(f'      <circle cx="{dot_x:.2f}" cy="{dot_y:.2f}" r="2" fill="{dot_f}"/>')
        body.append(
            f'      <text data-role="name" x="{lx}" y="{ly - 2:.2f}" fill="#fafafa" font-size="15" '
            f'font-weight="600" font-family="system-ui,sans-serif">{name_text}</text>'
        )
        body.append(
            f'      <text x="{lx}" y="{ly + 13:.2f}" fill="{sub_f}" font-size="10" '
            f'font-family="ui-monospace,monospace" letter-spacing="0.08em">{sub}</text>'
        )
        body.append("    </g>")
        body.append("  </g>")

    out = Path(__file__).resolve().parents[1] / "layouts/_partials/diagrams/exploded-platform.html"
    lines = [
        "{{- /* Exploded axonometric — diagram-design profile (type-exploded). ADR 0011 planes. */ -}}",
        '<svg class="dd dd-exploded dg" viewBox="0 285 880 520" role="img" aria-labelledby="dd-expl-t dd-expl-d">',
        '  <title id="dd-expl-t">Robotelos platform stack</title>',
        '  <desc id="dd-expl-d">From Kubernetes placement through control plane definitions, the data plane runtime, to agent surfaces.</desc>',
        '  {{ partial "diagrams/dd-styles.inc.html" (dict "id" "ddexpl" "x" 0 "y" 285 "w" 880 "h" 520) }}',
        f'  <line data-role="trace" x1="{trace_l:.2f}" y1="{trace_y0:.2f}" x2="{trace_l:.2f}" y2="{trace_y1:.2f}" '
        f'stroke="rgba(250,250,250,0.28)" stroke-width="0.8" stroke-dasharray="4,3"/>',
        f'  <line data-role="trace" x1="{trace_r:.2f}" y1="{trace_y0:.2f}" x2="{trace_r:.2f}" y2="{trace_y1:.2f}" '
        f'stroke="rgba(250,250,250,0.28)" stroke-width="0.8" stroke-dasharray="4,3"/>',
        f'  <g data-exploded data-origin="{ox} {oy}" data-gap="{gap}">',
        *body,
        "  </g>",
        '  <text x="24" y="500" fill="#71717a" font-size="8" font-family="ui-monospace,monospace" '
        'letter-spacing="0.14em">EXPLODED · BOTTOM → TOP</text>',
        "</svg>",
    ]
    out.write_text("\n".join(lines) + "\n", encoding="utf-8")
    print(f"wrote {out}")


if __name__ == "__main__":
    main()