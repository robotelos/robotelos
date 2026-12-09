// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The wire types of the Robotelos Conversation Protocol (protocol/wire.go, protocol/obligation.go), as far as a
// browser client needs them. Names are the JSON names of the Go types.

export type Cursor = { projection_id: string; epoch: string; sequence: number };

export type Part = { text?: string; data?: unknown; url?: string; mediaType?: string };

export type Event = {
  event_id: string;
  conversation_id: string;
  type: string;
  sender: string;
  created_at: string;
  content: unknown;
  state_key?: string | null;
};

export type Frame = { type: string; cursor: Cursor; event: Event };

export type Snapshot = {
  type: string;
  cursor: Cursor;
  conversation_version: number;
  state: Event[];
  timeline: { events: Event[]; older_token?: string };
};

export type WireError = { code: string; message?: string; retryable?: boolean; retry_after_ms?: number; successor?: string };

export type Receipt = {
  receipt_id: string;
  command_id: string;
  conversation_id?: string;
  disposition: string;
  events?: string[];
  error?: WireError;
};

export type Envelope = { id?: string; op?: string; ok?: boolean; push?: string; body?: unknown; result?: unknown; error?: WireError };

export type Command = { command_id: string; type: string; conversation_id?: string; target?: unknown; content?: unknown };

export type InitializeResult = {
  protocol_version: string;
  principal: string;
  capabilities: Record<string, unknown>;
  agreed?: Record<string, unknown>;
  downgrades?: string[];
  session_expires_at?: string;
};

export type SubscribeResult = { snapshot?: Snapshot; resumed?: boolean; cursor?: Cursor; up_to_date?: boolean; resnapshot_reason?: string };

export type Option = { id: string; label: string; description?: string };

export type ObligationContent = {
  kind?: string; // approval or choice; empty is an approval
  options?: Option[];
  version: number;
  status: string; // open, answered, ...
  raised_by: string;
  responders: string[];
  prompt?: Part[];
  expires_at?: string;
  answer?: { kind: string; option_id?: string; source?: string; via_event?: string };
  question_event_id?: string; // a choice: the message in which the agent asked it
};

export type SurfaceContent = {
  format: string; // a2ui/1.0, or text
  catalog_id?: string;
  revision: number;
  messages: unknown[];
  fallback?: Part[];
  obligation_id?: string;
  anchor_event_id?: string;
};

/** The protocol version this client speaks (protocol.Version in Go). */
export const PROTOCOL_VERSION = "1";

export const TYPE_MESSAGE = "robotelos.message";
export const TYPE_OBLIGATION = "robotelos.obligation";
export const TYPE_SURFACE = "robotelos.surface";
export const CMD_CREATE_CONVERSATION = "robotelos.create_conversation";
export const CMD_SUBMIT_MESSAGE = "robotelos.submit_message";
export const CMD_ANSWER_OBLIGATION = "robotelos.answer_obligation";
export const ACCEPTED = "ACCEPTED";

/** The capabilities a client reports at initialize (protocol/capabilities.go). */
export type ClientCapabilities = { ui?: { surfaces: { format: string; versions?: string[]; catalogs?: string[] }[] }; delivery?: { ephemeral?: boolean } };

/** A2UI 1.0 in the shape of the Go constant protocol.A2UI10. */
export const A2UI_10: { format: string; versions: string[] } = { format: "a2ui", versions: ["1.0"] };
