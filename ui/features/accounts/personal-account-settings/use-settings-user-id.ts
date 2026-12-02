'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { useQuery } from '@tanstack/react-query';

import { getCurrentUser, retryTransient } from '~/lib/accounts/accounts-client';

/** Server pages can pass userId; client-only routes resolve it from the Control API. */
export function usePersonalAccountSettingsUserId(userIdProp?: string): string | undefined {
  const me = useQuery({
    queryKey: ['current-user'],
    queryFn: getCurrentUser,
    enabled: !userIdProp,
    staleTime: 5 * 60_000,
    refetchOnWindowFocus: false,
    retry: retryTransient,
  });

  if (userIdProp) return userIdProp;
  if (me.isPending) return undefined;
  return me.data?.userId;
}