'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { ReactNode } from 'react';

import { PathRootProvider } from '~/components/path-bar/path-root';

import type { WorkspaceAccount } from '../_lib/server/load-workspace';
import { WorkspaceAccountSelector } from './workspace-account-selector';

/** Every path bar in a workspace starts with the workspace (#1800), which switches in place and keeps the page. */
export function WorkspacePathRoot(props: { accounts: WorkspaceAccount[]; current: WorkspaceAccount | null; children: ReactNode }) {
  return (
    <PathRootProvider root={<WorkspaceAccountSelector accounts={props.accounts} current={props.current} />}>
      {props.children}
    </PathRootProvider>
  );
}
