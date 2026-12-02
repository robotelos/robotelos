'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
import {
  useMutation,
  useQueryClient,
} from '@tanstack/react-query';

import {
  AccountsApiError,
  updatePersonalAccount,
} from '~/lib/accounts/accounts-client';

export type PersonalAccountUpdate = {
  name?: string;
  picture_url?: string | null;
};

export function useUpdateAccountData(accountId: string) {
  const cache = useQueryClient();
  return useMutation({
    mutationKey: ['account:update', accountId],
    mutationFn: async (data: PersonalAccountUpdate) => {
      const updated = await updatePersonalAccount({
        name: data.name,
        pictureUrl: data.picture_url,
      });
      if (updated.id !== accountId) {
        throw new AccountsApiError(409, 'personal account mismatch');
      }
      return updated;
    },
    onSuccess: () => {
      void cache.invalidateQueries({ queryKey: ['account:data'] });
      void cache.invalidateQueries({ queryKey: ['accounts:list'] });
      void cache.invalidateQueries({ queryKey: ['accounts:current-user'] });
    },
  });
}