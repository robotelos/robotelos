// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The part of A2UI 1.0 the server's surfaces use: a Card, Column and Row holding Text and Button, as built by the choice and
// approval surfaces of protocol/server. This turns the messages of a surface into a tree and a button's action into the
// command it stands for. It decides nothing: an action that is not an answer to an obligation is not an action here, so an agent
// cannot attach another one to its widget.

export type A2Node = {
  id: string;
  component: string;
  text?: string;
  variant?: string;
  children: A2Node[];
  action?: A2Action;
};

export type A2Action = { name: string; context: Record<string, unknown> };

type Component = { id: string; component: string; text?: string; variant?: string; child?: string; children?: string[]; action?: { event?: { name?: string; context?: Record<string, unknown> } } };

const MAX_DEPTH = 16;

/** buildTree reads the createSurface and updateComponents messages of a surface and returns the tree under the component "root"; null when there is none. */
export function buildTree(messages: unknown[]): A2Node | null {
  const components = new Map<string, Component>();
  for (const m of messages) {
    const update = (m as { updateComponents?: { components?: Component[] } } | null)?.updateComponents;
    for (const c of update?.components ?? []) if (c && typeof c.id === "string") components.set(c.id, c); // a later message replaces an earlier one
  }
  const build = (id: string, depth: number, path: Set<string>): A2Node | null => {
    const c = components.get(id);
    if (!c || depth > MAX_DEPTH || path.has(id)) return null; // a missing component, a loop or a tree that is too deep ends the branch
    const next = new Set(path).add(id);
    const ids = [...(c.child ? [c.child] : []), ...(c.children ?? [])];
    const event = c.action?.event;
    return {
      id: c.id,
      component: c.component,
      text: typeof c.text === "string" ? c.text : undefined,
      variant: c.variant,
      children: ids.flatMap((child) => build(child, depth + 1, next) ?? []),
      action: event && typeof event.name === "string" ? { name: event.name, context: event.context ?? {} } : undefined,
    };
  };
  return build("root", 0, new Set());
}

/** What a button of a surface asks for. */
export type SurfaceCommand = { kind: "choose"; obligationId: string; optionId: string } | { kind: "decide"; obligationId: string; approve: boolean };

/** commandOf is the command of a button's action, or null for any action that is not an answer to an obligation. */
export function commandOf(action: A2Action | undefined): SurfaceCommand | null {
  if (action?.name !== "robotelos.answer_obligation") return null;
  const { obligation_id: obligationId, option_id: optionId, choice } = action.context as { obligation_id?: unknown; option_id?: unknown; choice?: unknown };
  if (typeof obligationId !== "string" || obligationId === "") return null;
  if (typeof optionId === "string" && optionId !== "") return { kind: "choose", obligationId, optionId };
  if (choice === "approve" || choice === "reject") return { kind: "decide", obligationId, approve: choice === "approve" };
  return null;
}

/** textOfNode is all the text under a node, for a label. */
export function textOfNode(node: A2Node): string {
  return [node.text ?? "", ...node.children.map(textOfNode)].filter(Boolean).join(" ");
}
