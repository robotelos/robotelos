'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  useCallback,
} from 'react';

import {
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';

import {
  getCurrentUser,
  listAccounts,
  retryTransient,
} from '~/lib/accounts/accounts-client';

const PERSONAL_ACCOUNT_KEY = 'account:data';

export type PersonalAccountData = {
  id: string;
  name: string | null;
  picture_url: string | null;
  public_data?: Record<string, unknown>;
};

export function usePersonalAccountData(userId: string) {
  return useQuery({
    queryKey: [PERSONAL_ACCOUNT_KEY, userId],
    enabled: Boolean(userId),
    queryFn: async (): Promise<PersonalAccountData> => {
      const [me, accounts] = await Promise.all([getCurrentUser(), listAccounts()]);
      const personal = accounts.find((account) => account.isPersonalAccount);
      if (!personal) {
        throw new Error('personal account not found');
      }
      const name = personal.name?.trim() || me.displayName || me.email.split('@')[0] || null;
      const picture = personal.pictureUrl?.trim();
      return {
        id: personal.id,
        name,
        picture_url: picture ? picture : null,
        public_data: {},
      };
    },
    staleTime: 5 * 60_000,
    refetchOnWindowFocus: false,
    retry: retryTransient,
  });
}

// Marks the cached personal account of a user as stale so the next read goes to the server.
export function useRevalidatePersonalAccountDataQuery() {
  const client = useQueryClient();

  return useCallback(
    (ownerUserId: string) => client.invalidateQueries({ queryKey: [PERSONAL_ACCOUNT_KEY, ownerUserId] }),
    [client],
  );
}
