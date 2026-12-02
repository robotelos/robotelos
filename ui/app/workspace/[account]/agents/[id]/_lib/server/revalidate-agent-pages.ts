// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';

import { revalidatePath } from 'next/cache';

import pathsConfig from '~/config/paths.config';

const AGENT_LAYOUT_PATTERN = '/workspace/[account]/agents/[id]';

/**
 * Refreshes everything under any agent: sections, test cases and runs share the agent
 * layout. Next tags a layout by its route pattern, so a concrete path with the layout
 * kind would match nothing. The agents list shows name and status and is refreshed too.
 */
export function revalidateAgentPages(): void {
  revalidatePath(AGENT_LAYOUT_PATTERN, 'layout');
  revalidatePath(pathsConfig.app.workspaceAgents, 'page');
}
