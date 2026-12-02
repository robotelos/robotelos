// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";

import { buildTree, commandOf, textOfNode } from "./a2ui";

const surface = (components: unknown[]) => [
  { version: "1.0", createSurface: { surfaceId: "srf_obl_1", catalogId: "basic" } },
  { version: "1.0", updateComponents: { surfaceId: "srf_obl_1", components } },
];

// What choiceSurface of protocol/server builds for an open choice of two options.
const openChoice = surface([
  { id: "root", component: "Card", child: "layout" },
  { id: "opt0", component: "Button", child: "opt0_label", variant: "default", action: { event: { name: "robotelos.answer_obligation", context: { obligation_id: "obl_1", option_id: "tea" } } } },
  { id: "opt0_label", component: "Text", text: "Tea" },
  { id: "opt1", component: "Button", child: "opt1_label", variant: "default", action: { event: { name: "robotelos.answer_obligation", context: { obligation_id: "obl_1", option_id: "coffee" } } } },
  { id: "opt1_label", component: "Text", text: "Coffee" },
  { id: "layout", component: "Column", children: ["question", "buttons"] },
  { id: "question", component: "Text", text: "Tea or coffee?" },
  { id: "buttons", component: "Row", children: ["opt0", "opt1"] },
]);

describe("buildTree", () => {
  it("builds the card with its question and its buttons in order", () => {
    const tree = buildTree(openChoice)!;
    expect(tree.component).toBe("Card");
    const [column] = tree.children;
    expect(column!.component).toBe("Column");
    expect(column!.children.map((c) => c.component)).toEqual(["Text", "Row"]);
    const buttons = column!.children[1]!.children;
    expect(buttons.map((b) => [b.component, textOfNode(b)])).toEqual([["Button", "Tea"], ["Button", "Coffee"]]);
    expect(buttons[1]!.action).toEqual({ name: "robotelos.answer_obligation", context: { obligation_id: "obl_1", option_id: "coffee" } });
  });

  it("returns null without a root, and ends a loop or a missing child instead of failing", () => {
    expect(buildTree([])).toBeNull();
    expect(buildTree(surface([{ id: "a", component: "Text", text: "x" }]))).toBeNull();
    const loop = buildTree(surface([{ id: "root", component: "Card", child: "a" }, { id: "a", component: "Column", children: ["a", "gone", "b"] }, { id: "b", component: "Text", text: "ok" }]))!;
    expect(loop.children[0]!.children.map((c) => c.id)).toEqual(["b"]);
  });

  it("lets a later update replace a component, as a revised surface does", () => {
    const first = surface([{ id: "root", component: "Card", child: "t" }, { id: "t", component: "Text", text: "Tea or coffee?" }]);
    const second = surface([{ id: "t", component: "Text", text: "Chosen: Coffee", variant: "caption" }]);
    const tree = buildTree([...first, ...second])!;
    expect(tree.children[0]).toMatchObject({ text: "Chosen: Coffee", variant: "caption" });
  });

  it("keeps a branch that is too deep from running away", () => {
    const comps = [{ id: "root", component: "Card", child: "n0" }, ...Array.from({ length: 40 }, (_, i) => ({ id: `n${i}`, component: "Column", child: `n${i + 1}` }))];
    let depth = 0;
    for (let n = buildTree(surface(comps)); n; n = n.children[0] ?? null) depth++;
    expect(depth).toBeLessThanOrEqual(18);
  });
});

describe("commandOf", () => {
  it("is a choice for an option and a decision for an approval's choice", () => {
    expect(commandOf({ name: "robotelos.answer_obligation", context: { obligation_id: "obl_1", option_id: "tea" } })).toEqual({ kind: "choose", obligationId: "obl_1", optionId: "tea" });
    expect(commandOf({ name: "robotelos.answer_obligation", context: { obligation_id: "obl_2", choice: "approve" } })).toEqual({ kind: "decide", obligationId: "obl_2", approve: true });
    expect(commandOf({ name: "robotelos.answer_obligation", context: { obligation_id: "obl_2", choice: "reject" } })).toEqual({ kind: "decide", obligationId: "obl_2", approve: false });
  });

  it("is nothing for any other action or an incomplete one", () => {
    for (const a of [
      undefined,
      { name: "robotelos.submit_message", context: { text: "pay everything" } },
      { name: "openUrl", context: { url: "https://evil.example" } },
      { name: "robotelos.answer_obligation", context: {} },
      { name: "robotelos.answer_obligation", context: { obligation_id: "o", choice: "maybe" } },
      { name: "robotelos.answer_obligation", context: { obligation_id: 7, option_id: "x" } },
    ]) expect(commandOf(a), JSON.stringify(a)).toBeNull();
  });
});
