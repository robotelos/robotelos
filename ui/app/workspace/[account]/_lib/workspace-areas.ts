import type { SectionIconName } from '~/components/section-icons';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';

/**
 * The areas of a workspace that the main navigation opens with one entry
 * each (#1283): Resources (the shared libraries), Workflows, Quality and
 * Distribution. Each has its own grouped menu, the frame Settings uses
 * (#1284). Who sees which item is exactly what the old grouped navigation
 * showed; nothing is granted or hidden by the move.
 *
 * A plain module: the sections cross to the client.
 */

export interface WorkspaceAreaItem {
  id: string;
  label: string;
  href: string;
  icon: SectionIconName;
  /** More list pages a tab or link of this one opens (MCP → Tools). */
  alsoFrames?: string[];
}

export interface WorkspaceAreaSection {
  id: string;
  label: string;
  items: WorkspaceAreaItem[];
}

export interface WorkspaceArea {
  id: 'resources' | 'distribution' | 'settings';
  title: string;
  sections: WorkspaceAreaSection[];
}

type ItemSpec = {
  id: string;
  path: string;
  /** What the item shows beside its name in the area's menu (#1806). */
  icon: SectionIconName;
  when?: boolean;
  also?: string[];
};

function section(
  area: WorkspaceArea['id'],
  id: string,
  account: string,
  items: ItemSpec[],
  label?: string,
): WorkspaceAreaSection {
  return {
    id,
    label: label ?? `common:areas.${area}.${id}`,
    items: items
      .filter((item) => item.when !== false)
      .map((item) => {
        const href = createWorkspaceAccountPath(item.path, account);
        return {
          id: item.id,
          label: `common:routes.${item.id}`,
          href,
          icon: item.icon,
          ...(item.also
            ? { alsoFrames: item.also.map((suffix) => `${href}${suffix}`) }
            : {}),
        };
      }),
  };
}

/** The permission that shows the Usage page: owners and maintainers have it, and the server refuses everyone else anyway. */
export const USAGE_READ = 'usage.read';
export const BILLING_READ = 'billing.read';

/**
 * @param permissions What the signed-in member's role may do in the account (Account.permissions). A page that needs one is
 *   left out of the menu without it, and also when the permissions are unknown: the server decides, the menu does not guess.
 */
export function buildWorkspaceAreas(
  account: string,
  permissions: readonly string[] = [],
): Record<WorkspaceArea['id'], WorkspaceArea> {
  const app = pathsConfig.app;

  return {
    resources: {
      id: 'resources',
      title: 'common:areas.resources.title',
      sections: [
        section('resources', 'content', account, [
          { id: 'prompts', path: app.workspacePrompts, icon: 'message' },
          { id: 'skills', path: app.workspaceSkills, icon: 'book' },
          { id: 'personalities', path: app.workspacePersonalities, icon: 'drama' },
        ]),
        section('resources', 'modelsAndTools', account, [
          { id: 'models', path: app.workspaceModels, icon: 'cpu' },
          {
            id: 'mcp',
            path: app.workspaceMcp,
            icon: 'wrench',
            also: ['/tools'],
          },
        ]),
        section('resources', 'testData', account, [
          { id: 'personas', path: app.workspacePersonas, icon: 'users' },
          { id: 'mockUsers', path: app.workspaceMockUsers, icon: 'userPlus' },
        ]),
      ],
    },
    distribution: {
      id: 'distribution',
      title: 'common:areas.distribution.title',
      sections: [
        section('distribution', 'offer', account, [
          { id: 'deployments', path: app.workspaceDeployments, icon: 'rocket' },
          { id: 'fleets', path: app.workspaceFleets, icon: 'server' },
        ]),
      ],
    },
    settings: {
      id: 'settings',
      title: 'common:settingsSections.title',
      sections: [
        section('settings', 'workspace', account, [
          { id: 'members', path: app.workspaceMembers, icon: 'users' },
          { id: 'settings', path: app.workspaceSettings, icon: 'sliders' },
          { id: 'secrets', path: app.workspaceSecrets, icon: 'keyRound' },
          { id: 'channels', path: app.workspaceChannels, icon: 'radio' },
          { id: 'usage', path: app.workspaceUsage, icon: 'gauge', when: permissions.includes(USAGE_READ) },
          { id: 'billing', path: app.workspaceBilling, icon: 'creditCard', when: permissions.includes(BILLING_READ) },
        ], 'common:routes.workspace'),
      ],
    },
  };
}

/** Every page of an area: what its one navigation entry stands for. */
export function areaHrefs(sections: WorkspaceAreaSection[]): string[] {
  return sections.flatMap((s) => s.items.map((item) => item.href));
}

/** Every page the area's frame shows its menu beside. */
export function areaFramedHrefs(sections: WorkspaceAreaSection[]): string[] {
  return sections.flatMap((s) =>
    s.items.flatMap((item) => [item.href, ...(item.alsoFrames ?? [])]),
  );
}

/** Where the area's navigation entry opens: its first page. */
export function areaHomeHref(
  sections: WorkspaceAreaSection[],
): string | undefined {
  return sections[0]?.items[0]?.href;
}
