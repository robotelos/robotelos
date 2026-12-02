// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { isFailedPrecondition } from './refusal-code';

// The REST gateway renders FAILED_PRECONDITION (gRPC code 9) as HTTP 400, the same status as INVALID_ARGUMENT, and
// never as 412. A page that wants to tell "the resource is in use" from "the input is wrong" reads the gRPC code of
// the error body.
describe('a failed precondition', () => {
  it('is HTTP 400 with the gRPC code 9, which is what the gateway sends when a resource is in use', () => {
    expect(isFailedPrecondition({ status: 400, grpcCode: 9 })).toBe(true);
  });

  it('is not an invalid argument, which is also HTTP 400 but gRPC code 3', () => {
    expect(isFailedPrecondition({ status: 400, grpcCode: 3 })).toBe(false);
  });

  it('is not HTTP 412: the gateway never sends it, so an unrelated 412 is not "in use"', () => {
    expect(isFailedPrecondition({ status: 412 })).toBe(false);
    expect(isFailedPrecondition({ status: 412, grpcCode: 9 })).toBe(false);
  });

  it('is unknown when the body carried no code', () => {
    expect(isFailedPrecondition({ status: 400 })).toBe(false);
  });
});

describe('the in-use message', () => {
  it('names the kind, says an agent uses it and keeps the hint', async () => {
    const { inUseByAgentMessage } = await import('./refusal-code');
    expect(inUseByAgentMessage('prompt', 'remove it from the agent first')).toBe('This prompt is in use by an agent. Remove it from the agent first');
    expect(inUseByAgentMessage('skill', '')).toBe('This skill is in use by an agent.');
  });
});
