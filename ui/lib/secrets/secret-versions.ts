// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  ControlApiError,
  createClient,
  getSecret,
  revokeSecretVersion,
  type Secret,
  type SecretVersionState,
} from '@robotelos/control-api';

// The versions of a fleet secret and their state per environment, read and revoked through the SDK from the browser
// (the Next.js proxy carries the session cookie). Nothing here ever holds a value: the API returns none.

export type VersionStateName = 'GRANTED' | 'PENDING' | 'REVOKED' | 'UNRESOLVED' | 'UNSPECIFIED';

export interface VersionRow {
  versionId: string;
  environment: string;
  state: VersionStateName;
}

/**
 * What a secret shows: its versions, nothing (no granted version), or a refusal to read. The refusal says nothing about
 * whether the secret exists.
 */
export type VersionsView = { kind: 'versions'; versions: VersionRow[] } | { kind: 'empty' } | { kind: 'forbidden' };

/** The state without the enum prefix, as `robotelos get secret` prints it. */
export function stateName(state: SecretVersionState | undefined): VersionStateName {
  return (state ?? 'SECRET_VERSION_STATE_UNSPECIFIED').replace(/^SECRET_VERSION_STATE_/, '') as VersionStateName;
}

/** The id segment of a reference of one kind (`secret://models/{id}`), or undefined when it is not one. */
export function secretIdOf(ref: string | undefined, prefix: string): string | undefined {
  if (!ref?.startsWith(prefix)) return undefined;
  const id = ref.slice(prefix.length);
  return id === '' || id.includes('/') ? undefined : id;
}

/**
 * The view of a read. NOT_FOUND (a secret with no granted version) is shown as empty, a refusal to read as forbidden;
 * any other failure is thrown on.
 */
export function toVersionsView(result: Secret | unknown): VersionsView {
  if (result instanceof ControlApiError) {
    if (result.status === 404) return { kind: 'empty' };
    if (result.status === 403) return { kind: 'forbidden' };
    throw result;
  }
  if (result instanceof Error) throw result;
  const versions = (result as Secret).versions ?? [];
  if (versions.length === 0) return { kind: 'empty' };
  return {
    kind: 'versions',
    versions: versions.map((v) => ({ versionId: v.versionId ?? '', environment: v.environment ?? '', state: stateName(v.state) })),
  };
}

/**
 * The text of a failed revocation. The UI shows the Revoke button to every member and the server decides, so a refusal
 * (403) names what is missing: the manage permission of the resource.
 */
export function revokeErrorText(error: unknown): string {
  if (error instanceof ControlApiError && error.status === 403) {
    return 'You may not revoke this version: the manage permission of the resource is missing.';
  }
  const message = error instanceof Error ? error.message : '';
  return `The revocation was refused: ${message || 'the server did not accept it'}.`;
}

let browserClient:ReturnType<typeof createClient> | undefined;

function client() {
  browserClient ??= createClient({
    baseUrl: window.location.origin,
    fetch: (request) => fetch(new Request(request, { credentials: 'same-origin' })),
  });
  return browserClient;
}

export async function readSecretVersions(accountId: string, id: string): Promise<VersionsView> {
  try {
    return toVersionsView(await getSecret(client(), { accountId, id }));
  } catch (error) {
    return toVersionsView(error);
  }
}

export async function revokeVersion(accountId: string, id: string, versionId: string): Promise<VersionStateName> {
  return stateName((await revokeSecretVersion(client(), { accountId, id, versionId })).state);
}
