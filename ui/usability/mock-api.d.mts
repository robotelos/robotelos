// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

export const tasks: { id: number; name: string; start: string; prompt: string; done: string; rollouts: () => Record<string, unknown> }[];
export function createMock(options?: { port?: number; ui?: string }): {
  state: { task: number; rollouts: Record<string, unknown>; log: { at: number; task: number; kind: string; detail: string }[] };
  tasks: typeof tasks;
  listen(): Promise<number>;
  close(): Promise<void>;
};
