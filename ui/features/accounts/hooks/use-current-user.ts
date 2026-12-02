'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  useQuery,
} from '@tanstack/react-query';

import {
  getCurrentUser,
  retryTransient,
} from '~/lib/accounts/accounts-client';

export function useCurrentUser() {
  return useQuery({
    queryKey: ['accounts:current-user'],
    queryFn: getCurrentUser,
    staleTime: 5 * 60_000,
    refetchOnWindowFocus: false,
    retry: retryTransient,
  });
}