// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useTranslation as useT } from 'react-i18next';
import { Plus as PlusIcon } from 'lucide-react';
import NextLink from 'next/link';

import { Button } from '~/components/ui/button';
import pathsConfig from '~/config/paths.config';
import { useWorkspaceCapabilities } from '~/workspace/[account]/_lib/use-workspace-capabilities';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

/** The "create agent" action of the agents page. */
export function AgentsPageToolbar() {
  const { t: label } = useT('agent');
  const { canCreateAgents } = useWorkspaceCapabilities();
  const target = useWorkspacePath(pathsConfig.app.workspaceAgentsNew);

  return (
    <div className="gap-2 flex flex-wrap">
      {canCreateAgents && (
        <NextLink href={target} data-test="agents-new-link">
          <Button>
            <PlusIcon className="size-4 mr-2" />
            {label('createAgent', { defaultValue: 'Create Agent' })}
          </Button>
        </NextLink>
      )}
    </div>
  );
}
