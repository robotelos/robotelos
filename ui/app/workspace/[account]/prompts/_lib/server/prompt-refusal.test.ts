// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from 'vitest';

vi.mock('server-only', () => ({}));

const { ControlApiError } = await import('~/lib/control-api');
const { refusalOf } = await import('./prompt-refusal');

// An agent release that pins the prompt makes the API answer FAILED_PRECONDITION (HTTP 400, gRPC code 9). The person
// reads that the prompt is in use by an agent, and still reads the server's hint about what to do.
describe('the refusal of a prompt that an agent pins', () => {
  it('says the prompt is in use by an agent and keeps the hint of the server', () => {
    const refusal = refusalOf(new ControlApiError(400, 'an agent release uses this prompt: remove it from the agent first', [], 9));
    expect(refusal).toMatchObject({ code: 'in_use' });
    expect(refusal?.message).toMatch(/in use by an agent/i);
    expect(refusal?.message).toContain('remove it from the agent first');
  });

  it('is not claimed for an invalid argument', () => {
    expect(refusalOf(new ControlApiError(400, 'name is required', [], 3))?.message).not.toMatch(/in use by an agent/i);
  });
});
