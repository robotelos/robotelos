'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  useQueryClient,
} from '@tanstack/react-query';

import {
  useRevalidatePersonalAccountDataQuery,
  type PersonalAccountData,
} from '../hooks/use-personal-account-data';
import {
  type PersonalAccountUpdate,
} from '../hooks/use-update-account';

import {
  UpdateAccountImageForm,
} from './update-account-image-form';

export function UpdateAccountImageFormContainer({
  user,
  ownerUserId,
}: {
  user: PersonalAccountData;
  ownerUserId: string;
}) {
  const cache = useQueryClient();
  const refreshAccount = useRevalidatePersonalAccountDataQuery();

  return (
    <UpdateAccountImageForm
      pictureUrl={user.picture_url}
      accountId={user.id}
      onUpdate={(data: PersonalAccountUpdate) => {
        cache.setQueryData<PersonalAccountData | undefined>(['account:data', ownerUserId], (previous) => {
          if (!previous) return previous;
          return {
            ...previous,
            picture_url: data.picture_url ?? previous.picture_url,
          };
        });
        void refreshAccount(ownerUserId);
      }}
    />
  );
}