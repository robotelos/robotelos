// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useTranslation as useT } from 'react-i18next';
import { PlusCircle as AddIcon } from 'lucide-react';
import NextLink from 'next/link';

import { Button } from '~/components/ui/button';
import pathsConfig from '~/config/paths.config';
import { useWorkspaceCapabilities } from '~/workspace/[account]/_lib/use-workspace-capabilities';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

/** Link to the "new skill" page, shown only when the person may create skills. */
export function SkillsPageToolbar() {
  const { t: label } = useT('skills');
  const { canCreateSkills } = useWorkspaceCapabilities();
  const target = useWorkspacePath(pathsConfig.app.workspaceSkillsNew);

  if (!canCreateSkills) return null;

  return (
    <div className="flex gap-2 items-center">
      <NextLink href={target} data-test="skills-new-link">
        <Button className="gap-2 inline-flex items-center">
          <AddIcon className="size-4" />
          {label('newSkill')}
        </Button>
      </NextLink>
    </div>
  );
}
