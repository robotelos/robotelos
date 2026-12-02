'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { useQueryClient } from '@tanstack/react-query';

import {
  type PersonalAccountData,
  useRevalidatePersonalAccountDataQuery,
} from '../hooks/use-personal-account-data';
import type { PersonalAccountUpdate } from '../hooks/use-update-account';

import { UpdateAccountDetailsForm } from './update-account-details-form';

type Props = { user: PersonalAccountData; ownerUserId: string };

// Shows the name form for the loaded account and, after a save, patches the cached account at once
// and then reads it again from the server.
export function UpdateAccountDetailsFormContainer({ user, ownerUserId }: Props) {
  const cache = useQueryClient();
  const refresh = useRevalidatePersonalAccountDataQuery();

  const applyPatch = (patch: PersonalAccountUpdate) => {
    cache.setQueryData<PersonalAccountData | undefined>(['account:data', ownerUserId], (old) =>
      old ? { ...old, name: patch.name ?? old.name } : old,
    );
    void refresh(ownerUserId);
  };

  return <UpdateAccountDetailsForm accountId={user.id} displayName={user.name ?? ''} onUpdate={applyPatch} />;
}
