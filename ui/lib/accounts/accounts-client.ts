// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  ControlApiError,
  createClient,
  unwrap,
  type components,
} from '@robotelos/control-api';

import type { ApiAccount, ApiAccountMembers, ApiInvitation } from './accounts-wire';

// The Accounts service of the Control API, called from the browser through the Next.js proxy, which carries the session
// cookie (the same way the Deployments screens read). Uses @robotelos/control-api (generated from the same OpenAPI as the gateway).

export { ControlApiError as AccountsApiError };

type SdkAccount = components['schemas']['v1Account'];
type SdkCurrentUser = components['schemas']['v1CurrentUser'];
type SdkInvitation = components['schemas']['v1AccountInvitation'];
type SdkMembers = components['schemas']['v1AccountMembers'];

function browserBaseUrl(): string {
  if (typeof window !== 'undefined') return window.location.origin;
  return process.env.NEXT_PUBLIC_APP_ORIGIN ?? 'http://localhost:3000';
}

let browserClient: ReturnType<typeof createClient> | undefined;

function client() {
  if (!browserClient) {
    browserClient = createClient({
      baseUrl: browserBaseUrl(),
      fetch: (request) => fetch(new Request(request, { credentials: 'same-origin' })),
    });
  }
  return browserClient;
}

function mapAccount(account: SdkAccount | undefined): ApiAccount {
  if (!account?.id) throw new ControlApiError(502, '');
  return {
    id: account.id,
    name: account.name ?? '',
    slug: account.slug,
    isPersonalAccount: account.isPersonalAccount,
    accountRole: account.accountRole,
    pictureUrl: account.pictureUrl,
    permissions: account.permissions,
    kind: account.kind === 'customers' ? 'customers' : account.kind === 'members' ? 'members' : undefined,
  };
}

function mapInvitation(invitation: SdkInvitation | undefined): ApiInvitation {
  if (!invitation?.id) throw new ControlApiError(502, '');
  return {
    id: invitation.id,
    email: invitation.email ?? '',
    accountRole: invitation.accountRole ?? '',
    invitedBy: invitation.invitedBy,
    inviterName: invitation.inviterName,
    accountName: invitation.accountName,
    accountSlug: invitation.accountSlug,
    accountId: invitation.accountId,
    token: invitation.token,
    expiresAt: invitation.expiresAt,
    isExpired: invitation.isExpired,
  };
}

function mapMembers(raw: SdkMembers | undefined): ApiAccountMembers {
  if (!raw) throw new ControlApiError(502, '');
  return {
    account: raw.account ? mapAccount(raw.account) : undefined,
    members: raw.members?.map((member) => ({
      userId: member.userId ?? '',
      email: member.email ?? '',
      displayName: member.displayName,
      accountRole: member.accountRole ?? '',
      isPrimaryOwner: member.isPrimaryOwner,
    })),
    invitations: raw.invitations?.map(mapInvitation),
    canManageInvitations: raw.canManageInvitations,
  };
}

export interface ApiCurrentUser {
  userId: string;
  email: string;
  displayName?: string;
  activeAccountId?: string;
}

export const getCurrentUser = async (): Promise<ApiCurrentUser> => {
  const me = unwrap(await client().GET('/api/v1/users/me'));
  return {
    userId: me.userId ?? '',
    email: me.email ?? '',
    displayName: me.displayName,
    activeAccountId: me.activeAccountId,
  };
};

export async function listAccounts(): Promise<ApiAccount[]> {
  const listed = unwrap(await client().GET('/api/v1/accounts'));
  return (listed.accounts ?? []).map((account) => mapAccount(account));
}

export const createAccount = async (name: string, kind?: 'members' | 'customers'): Promise<ApiAccount> =>
  mapAccount(unwrap(await client().POST('/api/v1/accounts', { body: kind ? { name, kind } : { name } })));

export const setActiveAccount = async (accountId: string) => {
  const selected = unwrap(
    await client().POST('/api/v1/users/me/active-account', { body: { accountId } }),
  );
  return { account: selected.account ? mapAccount(selected.account) : undefined };
};

export type PersonalAccountPatch = {
  name?: string;
  pictureUrl?: string | null;
};

export const deletePersonalAccount = async (confirmEmail: string): Promise<void> => {
  unwrap(
    await client().DELETE('/api/v1/users/me/personal-account', {
      body: { confirmEmail },
    }),
  );
};

export const updatePersonalAccount = async (patch: PersonalAccountPatch): Promise<ApiAccount> => {
  const body: { name?: string; pictureUrl?: string } = {};
  if (patch.name !== undefined) body.name = patch.name;
  if (patch.pictureUrl !== undefined && patch.pictureUrl !== null) body.pictureUrl = patch.pictureUrl;
  if (patch.pictureUrl === null) body.pictureUrl = '';
  return mapAccount(
    unwrap(await client().PATCH('/api/v1/users/me/personal-account', { body })),
  );
};

export const getAccountMembers = async (accountId: string): Promise<ApiAccountMembers> =>
  mapMembers(
    unwrap(
      await client().GET('/api/v1/accounts/{accountId}/members', {
        params: { path: { accountId } },
      }),
    ),
  );

export async function createInvitation(
  accountId: string,
  email: string,
  accountRole: string,
): Promise<ApiInvitation> {
  const result = unwrap(
    await client().POST('/api/v1/accounts/{accountId}/invitations', {
      params: { path: { accountId } },
      body: { email, accountRole },
    }),
  );
  return mapInvitation(result.invitation);
}

export const revokeInvitation = async (accountId: string, invitationId: string): Promise<void> => {
  unwrap(
    await client().DELETE('/api/v1/accounts/{accountId}/invitations/{invitationId}', {
      params: { path: { accountId, invitationId } },
    }),
  );
};

export const getInvitation = async (token: string): Promise<ApiInvitation> =>
  mapInvitation(
    unwrap(
      await client().GET('/api/v1/invitations/{token}', {
        params: { path: { token } },
      }),
    ),
  );

export const acceptInvitation = async (token: string): Promise<ApiAccount> =>
  mapAccount(
    unwrap(
      await client().POST('/api/v1/invitations/{token}/accept', {
        params: { path: { token } },
      }),
    ),
  );

/** The environment and the fleet of the gateway a conversation token is for (the UI server's /robocop/target). */
export type ConversationTarget = { environment: string; fleetId: string };

export type ConversationToken = { accessToken: string; expiresAt: string; participantId: string; accountId: string };

/**
 * issueConversationToken asks the Control API for a token for the gateway of one environment of one fleet. Both are always
 * sent: the gateway accepts only a token whose audience names its own environment and fleet.
 */
export async function issueConversationToken(accountId: string, target: ConversationTarget): Promise<ConversationToken> {
  const issued = unwrap(
    await client().POST('/api/v1/accounts/{accountId}/conversation-token', {
      params: { path: { accountId } },
      body: { environment: target.environment, fleetId: target.fleetId },
    }),
  );
  if (!issued.accessToken || !issued.expiresAt) throw new ControlApiError(502, 'The Control API returned no conversation token.');
  return {
    accessToken: issued.accessToken,
    expiresAt: issued.expiresAt,
    participantId: issued.participantId ?? '',
    accountId: issued.accountId ?? accountId,
  };
}

/** react-query's retry rule for these reads: a refusal (4xx) is the answer and is not asked again; a failure of the network or the server is, twice. */
export function retryTransient(failureCount: number, error: unknown): boolean {
  if (error instanceof ControlApiError && error.status >= 400 && error.status < 500) return false;
  return failureCount < 2;
}