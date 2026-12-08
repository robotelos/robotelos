// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { Event, ObligationContent, Option, Part, SurfaceContent } from "./types";
import { TYPE_MESSAGE, TYPE_OBLIGATION, TYPE_SURFACE } from "./types";
import type { View } from "./view";

export type ChatMessage = { id: string; sender: string; mine: boolean; text: string; at: string };

export type ObligationView = {
  id: string;
  kind: "choice" | "approval";
  status: string;
  version: number;
  prompt: string;
  options: Option[];
  selected?: string;
  /** How the answer came in: command, ui, voice or text. */
  source?: string;
  responders: string[];
  open: boolean;
};

export type SurfaceView = {
  id: string;
  obligationId?: string;
  anchorEventId?: string;
  format: string;
  revision: number;
  messages: unknown[];
  /** The plain text of the surface: what a client that cannot draw it shows. */
  fallback: string;
};

export type ConversationProjection = { messages: ChatMessage[]; obligations: ObligationView[]; surfaces: SurfaceView[] };

export const textOf = (parts: Part[] | undefined): string =>
  (parts ?? []).flatMap((p) => (typeof p.text === "string" ? [p.text] : [])).join("\n");

const messageOf = (e: Event, me: string): ChatMessage => ({
  id: e.event_id,
  sender: e.sender,
  mine: e.sender === me,
  text: textOf((e.content as { parts?: Part[] }).parts),
  at: e.created_at,
});

const obligationOf = (e: Event): ObligationView => {
  const c = e.content as ObligationContent;
  return {
    id: e.state_key ?? e.event_id,
    kind: c.kind === "choice" ? "choice" : "approval",
    status: c.status,
    version: c.version,
    prompt: textOf(c.prompt),
    options: c.options ?? [],
    selected: c.answer?.option_id,
    source: c.answer?.source,
    responders: c.responders ?? [],
    open: c.status === "open",
  };
};

const surfaceOf = (e: Event): SurfaceView => {
  const c = e.content as SurfaceContent;
  return {
    id: e.state_key ?? e.event_id,
    obligationId: c.obligation_id,
    anchorEventId: c.anchor_event_id,
    format: c.format,
    revision: c.revision,
    messages: c.messages ?? [],
    fallback: textOf(c.fallback),
  };
};

/** project reduces a view to what a page shows: messages in order, the obligations and the surfaces, each as of now. `me` is the participant id of the person. */
export function project(view: View, me: string): ConversationProjection {
  return {
    messages: view.timeline.filter((e) => e.type === TYPE_MESSAGE).map((e) => messageOf(e, me)),
    obligations: view.stateEvents(TYPE_OBLIGATION).map(obligationOf).sort((a, b) => a.id.localeCompare(b.id)),
    surfaces: view.stateEvents(TYPE_SURFACE).map(surfaceOf).sort((a, b) => a.id.localeCompare(b.id)),
  };
}
