// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// @robotelos/sdk, a plain folder aliased in tsconfig.json: the runtime channel keys the pages import.

/** Runtime modality and connector channels. */
export const AGENT_RUNTIME_CHANNELS = [
  'whatsapp',
  'app',
  'web',
  'ivr',
  'discord',
  'gchat',
  'slack',
  'teams',
  'telegram',
  'github',
  'gitlab',
  'linear',
] as const;

/** Workspace-defined channel key. */
export type AgentRuntimeChannel = string;
