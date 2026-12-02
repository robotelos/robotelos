// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

/**
 * Whether a failed Control API call is a FAILED_PRECONDITION: the request is well formed but the state of the
 * resource forbids it (a prompt, skill, model or tool that an agent still pins, a release with nothing new). The
 * REST gateway renders it as HTTP 400 (the same status as INVALID_ARGUMENT) with the gRPC code in the body, so the
 * code tells them apart; HTTP 412 is never sent.
 */
export function isFailedPrecondition(error: { status: number; grpcCode?: number }): boolean {
  return error.status === 400 && error.grpcCode === 9;
}

/**
 * The sentence a delete dialog shows when an agent still pins the resource: it says plainly that the resource is in
 * use by an agent, then keeps the server's own hint (what to remove first). `kind` is the person-facing noun.
 */
export function inUseByAgentMessage(kind: string, serverMessage: string): string {
  const hint = serverMessage.trim();
  const lead = `This ${kind} is in use by an agent.`;
  return hint === "" ? lead : `${lead} ${hint.charAt(0).toUpperCase()}${hint.slice(1)}`;
}
