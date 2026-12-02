'use client';

import { useState } from 'react';

import Link from 'next/link';
import { useParams, useRouter } from 'next/navigation';

import { ColumnDef } from '@tanstack/react-table';
import { Copy, MoreHorizontal, Pencil, Trash } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { isActionRefusal } from '~/lib/action-refusal';
import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '~/components/ui/dropdown-menu';

import { EntityTable } from '~/components/entity-table';
import pathsConfig from '~/config/paths.config';
import { timeAgo } from '~/lib/utils/time-ago';
import { useWorkspaceCapabilities } from '~/workspace/[account]/_lib/use-workspace-capabilities';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import { deleteSkillAction } from '../_lib/server/delete-skill-action';
import { duplicateSkillAction } from '../_lib/server/duplicate-skill-action';
import type { SkillWithVersion } from '../_lib/server/load-skills';

export function SkillsTable(props: {
  data: SkillWithVersion[];
  page: number;
  pageSize: number;
  pageCount: number;
}) {
  const router = useRouter();
  const { t } = useTranslation('skills');
  const capabilities = useWorkspaceCapabilities();
  const { account } = useParams<{ account: string }>();
  const [nowMs] = useState(() => Date.now());
  const skillsBasePath = useWorkspacePath(pathsConfig.app.workspaceSkills);

  return (
    <EntityTable
      {...props}
      entityType="Skill"
      translationNamespace="skills"
      onDeleteAction={async (id) => {
        const expectedVersion = Number(props.data.find((skill) => skill.id === id)?.version);
        const result = await deleteSkillAction(account, { id, expectedVersion });
        // A refusal comes back as data; thrown here, its message reaches the dialog.
        if (isActionRefusal(result)) throw new Error(result.message);
        router.refresh();
      }}
      onDuplicateAction={async (id) => {
        const result = await duplicateSkillAction(account, id);
        if (isActionRefusal(result)) throw new Error(result.message);
      }}
      columns={(actions) =>
        getColumns(t, router, nowMs, skillsBasePath, actions, capabilities)
      }
    />
  );
}

function getColumns(
  t: ReturnType<typeof useTranslation<'skills'>>['t'],
  router: ReturnType<typeof useRouter>,
  nowMs: number,
  skillsBasePath: string,
  {
    onDuplicate: handleDuplicate,
    onDelete: handleDelete,
  }: {
    onDuplicate: (skill: SkillWithVersion) => void;
    onDelete: (skill: SkillWithVersion) => void;
  },
  capabilities: ReturnType<typeof useWorkspaceCapabilities>,
): ColumnDef<SkillWithVersion>[] {
  const hrefFor = (id: string) => `${skillsBasePath}/${id}`;

  // Navigate to edit page on double-click
  const handleRowDoubleClick = (skill: SkillWithVersion) => {
    router.push(hrefFor(skill.id));
  };

  return [
    {
      header: t('name', { defaultValue: 'Name' }),
      accessorKey: 'name',
      cell: ({ row }) => (
        <div
          className="cursor-pointer"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          <Link
            href={hrefFor(row.original.id)}
            className="font-medium hover:underline"
          >
            {row.original.name}
          </Link>
        </div>
      ),
    },
    {
      header: t('common:workspaceScopeColumn', {
        defaultValue: 'Scope',
      }),
      id: 'workspace_scope',
      cell: ({ row }) => {
        const label = t('common:workspaceScopeTeamShared', {
          defaultValue: 'Team',
        });
        return (
          <div
            className="cursor-pointer"
            onDoubleClick={() => handleRowDoubleClick(row.original)}
          >
            <Badge variant="outline">{label}</Badge>
          </div>
        );
      },
    },
    {
      header: t('description', { defaultValue: 'Description' }),
      accessorKey: 'description',
      cell: ({ row }) => (
        <div
          className="cursor-pointer"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          <span className="text-muted-foreground line-clamp-2 text-sm">
            {row.original.description}
          </span>
        </div>
      ),
    },
    {
      header: t('enabledTools', { defaultValue: 'Enabled Tools' }),
      accessorKey: 'enabled_tools_count',
      cell: ({ row }) => (
        <div
          className="cursor-pointer"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          <span className="text-xs text-muted-foreground">
            {row.original.enabled_tools_count}
          </span>
        </div>
      ),
    },
    {
      header: t('examples', { defaultValue: 'Examples' }),
      accessorKey: 'examples_count',
      cell: ({ row }) => (
        <div
          className="cursor-pointer"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          <span className="text-xs text-muted-foreground">
            {row.original.examples_count}
          </span>
        </div>
      ),
    },
    {
      header: t('versionCount', { defaultValue: 'Versions' }),
      accessorKey: 'version_count',
      cell: ({ row }) => (
        <div
          className="cursor-pointer"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          <span className="text-xs text-muted-foreground">
            {row.original.version_count}
          </span>
        </div>
      ),
    },
    {
      header: t('latestVersion', { defaultValue: 'Latest Version' }),
      accessorKey: 'version',
      cell: ({ row }) => (
        <div
          className="cursor-pointer"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          <span className="text-xs text-muted-foreground">
            {row.original.version}
          </span>
        </div>
      ),
    },
    {
      header: t('updated_at', { defaultValue: 'Last Updated' }),
      accessorKey: 'updated_at',
      cell: ({ row }) => (
        <div
          className="cursor-pointer"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          <span
            className="text-xs text-muted-foreground"
            suppressHydrationWarning
          >
            {timeAgo(row.original.updated_at, nowMs)}
          </span>
        </div>
      ),
    },
    {
      header: '',
      id: 'actions',
      cell: ({ row }) => {
        const skill = row.original;

        // The COPY action is not one of these three. It is a capability of its own
        // (`assets.copy_across_projects`), independently decided by the server, so a role
        // that may copy a visible asset into another project but not edit or delete it
        // here must still be offered the menu. Today the capability is owner-only and an
        // owner holds all three, so this condition never fires -- but the permission was
        // built to be grantable to other roles, and on the day it is, this early return
        // would silently remove the entry point in five of the six lists.
        if (
          !capabilities.canUpdateSkills &&
          !capabilities.canCreateSkills &&
          !capabilities.canDeleteSkills &&
          !capabilities.canCopyAssetsAcrossProjects
        ) {
          return null;
        }

        return (
          <div className="justify-end flex">
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  variant="ghost"
                  size="icon"
                  type="button"
                  data-test="skill-row-actions-menu"
                  aria-label={t('rowActionsMenuAriaLabel', {
                    name: skill.name,
                    defaultValue: `More options for skill "${skill.name}"`,
                  })}
                >
                  <MoreHorizontal className="size-4" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                {capabilities.canUpdateSkills ? (
                  <DropdownMenuItem asChild>
                    <Link
                      href={hrefFor(skill.id)}
                      className="flex items-center"
                    >
                      <Pencil className="size-4 mr-2" />{' '}
                      {t('edit', { defaultValue: 'Edit' })}
                    </Link>
                  </DropdownMenuItem>
                ) : null}
                {capabilities.canCreateSkills ? (
                  <DropdownMenuItem onClick={() => handleDuplicate(skill)}>
                    <Copy className="size-4 mr-2" />{' '}
                    {t('duplicate', { defaultValue: 'Duplicate' })}
                  </DropdownMenuItem>
                ) : null}
                {capabilities.canDeleteSkills ? (
                  <DropdownMenuItem
                    onClick={() => handleDelete(skill)}
                    className="text-red-600"
                    data-test="skill-row-delete"
                  >
                    <Trash className="size-4 mr-2" />{' '}
                    {t('delete', { defaultValue: 'Delete' })}
                  </DropdownMenuItem>
                ) : null}
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        );
      },
    },
  ];
}
