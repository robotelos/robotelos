// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  Bot,
  Library,
  MessageSquare,
  Rocket,
  Settings,
} from 'lucide-react';

import {
  type NavigationConfig,
  NavigationConfigSchema,
} from '~/config/navigation-config.schema';

import {
  areaHrefs,
  areaHomeHref,
  buildWorkspaceAreas,
} from '../app/workspace/[account]/_lib/workspace-areas';
import pathsConfig from './paths.config';

// One entry per area, with that area's pages in the
// contextual menu beside the content. This Go app shows only the areas whose pages exist here.

const iconClasses = 'w-4';

const createPath = (template: string, account: string) => template.replace('[account]', account);

function getWorkspaceRoutes(account: string) {
  const areas = buildWorkspaceAreas(account);
  const entries = [
    {
      label: 'common:routes.agents',
      path: createPath(pathsConfig.app.workspaceAgents, account),
      description: 'common:navDescriptions.agents',
      Icon: <Bot className={iconClasses} />,
    },
    {
      label: 'common:routes.chat',
      path: createPath(pathsConfig.app.workspaceChat, account),
      description: 'common:navDescriptions.chat',
      Icon: <MessageSquare className={iconClasses} />,
    },
    {
      label: areas.distribution.title,
      path: areaHomeHref(areas.distribution.sections) ?? createPath(pathsConfig.app.workspaceDeployments, account),
      activePaths: areaHrefs(areas.distribution.sections),
      description: 'common:navDescriptions.distribution',
      Icon: <Rocket className={iconClasses} />,
    },
    {
      label: areas.resources.title,
      path: areaHomeHref(areas.resources.sections) ?? createPath(pathsConfig.app.workspaceModels, account),
      activePaths: areaHrefs(areas.resources.sections),
      description: 'common:navDescriptions.resources',
      Icon: <Library className={iconClasses} />,
    },
    {
      label: areas.settings.title,
      path: areaHomeHref(areas.settings.sections) ?? createPath(pathsConfig.app.workspaceSettings, account),
      activePaths: areaHrefs(areas.settings.sections),
      description: 'common:navDescriptions.settings',
      Icon: <Settings className={iconClasses} />,
    },
  ];

  return [
    { label: 'common:routes.workspace', hideLabel: true, collapsible: false, children: entries },
  ] satisfies NavigationConfig['routes'];
}

export function getWorkspaceNavigationConfig(account: string) {
  const routes = getWorkspaceRoutes(account);
  const sidebarCollapsed = process.env.NEXT_PUBLIC_HOME_SIDEBAR_COLLAPSED;
  return NavigationConfigSchema.parse({ sidebarCollapsed, routes });
}
