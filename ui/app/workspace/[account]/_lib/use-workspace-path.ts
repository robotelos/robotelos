// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { createWorkspaceAccountPath } from '~/config/paths.config';
import { useParams } from 'next/navigation';

/** Resolves a workspace-relative path against the account in the current URL. */
export const useWorkspacePath = (path: string): string => {
  const { account } = useParams<{ account: string }>();
  return createWorkspaceAccountPath(path, account);
};
