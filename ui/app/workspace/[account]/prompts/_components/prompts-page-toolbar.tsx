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

/** The "create prompt" action of the prompts page. */
export function PromptsPageToolbar() {
  const { t: label } = useT('prompts');
  const { canCreatePrompts } = useWorkspaceCapabilities();
  const target = useWorkspacePath(pathsConfig.app.workspacePromptsNew);

  if (!canCreatePrompts) return null;

  return (
    <div className="gap-2 flex items-center">
      <NextLink href={target} data-test="prompts-new-link">
        <Button className="gap-2 inline-flex items-center">
          <PlusIcon className="size-4" />
          {label('createPrompt')}
        </Button>
      </NextLink>
    </div>
  );
}
