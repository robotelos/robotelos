'use client';

import { AppRouterInstance } from 'next/dist/shared/lib/app-router-context.shared-runtime';
import Link from 'next/link';
import { useParams, useRouter } from 'next/navigation';

import { ColumnDef, Row } from '@tanstack/react-table';
import { TFunction } from 'i18next';
import { Copy, MoreHorizontal, Pencil, Trash } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { DeleteNeedsConfirmationError } from '~/components/confirm-delete-modal';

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
import { formatUtcTimestamp } from '~/lib/format-timestamp';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import { deletePersonaAction } from '../_lib/server/delete-persona-action';
import { duplicatePersonaAction } from '../_lib/server/duplicate-persona-action';
import type { PersonaRow } from '../_lib/persona-wire';

type Persona = PersonaRow;

export function PersonasTable(props: {
  data: Persona[];
  page: number;
  pageSize: number;
  pageCount: number;
  currentUserId: string;
}) {
  const router = useRouter();
  const params = useParams<{ account: string }>();
  const { t } = useTranslation('personas');
  const personaPathTemplate = useWorkspacePath(
    pathsConfig.app.workspacePersona,
  );
  const getPersonaPath = (id: string) => personaPathTemplate.replace(':id', id);

  return (
    <EntityTable
      {...props}
      entityType="Persona"
      translationNamespace="personas"
      deleteTitleKey="deletePersonaTitle"
      deleteDescriptionKey="deletePersonaDescription"
      onDeleteAction={async (id, options) => {
        const row = props.data.find((item) => item.id === id);
        const result = await deletePersonaAction(params.account, id, row?.version ?? 1, options?.force ?? false);
        if (!result.success) {
          if (result.conflict === 'version') {
            throw new DeleteNeedsConfirmationError(t('deleteConflict'), [], t('deleteConflictConsequence'));
          }
          throw new Error(result.error);
        }
        router.refresh();
      }}
      onDuplicateAction={async (id) => {
        const result = await duplicatePersonaAction(params.account, id);
        if (!result.success) throw new Error(result.error);
      }}
      columns={(actions) =>
        getColumns(t, router, actions, getPersonaPath, props.currentUserId)
      }
    />
  );
}

function getColumns(
  t: TFunction,
  router: AppRouterInstance,
  {
    onDuplicate: handleDuplicate,
    onDelete: handleDelete,
  }: {
    onDuplicate: (persona: Persona) => void;
    onDelete: (persona: Persona) => void;
  },
  getPersonaPath: (id: string) => string,
  currentUserId: string,
): ColumnDef<Persona>[] {
  const handleRowDoubleClick = (persona: Persona) => {
    router.push(getPersonaPath(persona.id));
  };
  return [
    {
      header: t('name', { defaultValue: 'Name' }),
      accessorKey: 'name',
      cell: ({ row }) => (
        <div onDoubleClick={() => handleRowDoubleClick(row.original)}>
          <Link
            className="font-medium hover:underline"
            data-test="persona-row-name"
            href={getPersonaPath(row.original.id)}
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
      cell: ({ row }) => (
        <div onDoubleClick={() => handleRowDoubleClick(row.original)}>
          <Badge variant="outline">
            {row.original.scope === 'personal'
              ? t('common:workspaceScopePersonal', { defaultValue: 'Personal' })
              : t('common:workspaceScopeTeamShared', { defaultValue: 'Team' })}
          </Badge>
        </div>
      ),
    },
    {
      header: t('description', { defaultValue: 'Description' }),
      accessorKey: 'description',
      cell: ({ row }) => (
        <div onDoubleClick={() => handleRowDoubleClick(row.original)}>
          <span className="text-sm text-muted-foreground">
            {row.original.description || '-'}
          </span>
        </div>
      ),
    },
    {
      header: t('language'),
      accessorKey: 'language',
      cell: ({ row }) => (
        <div data-test="persona-row-language" onDoubleClick={() => handleRowDoubleClick(row.original)}>
          <span className="text-sm">{t(`language${row.original.language}`, { defaultValue: row.original.language })}</span>
        </div>
      ),
    },
    {
      header: t('tone', { defaultValue: 'Tone' }),
      accessorKey: 'tone',
      cell: ({ row }) => (
        <div data-test="persona-row-tone" onDoubleClick={() => handleRowDoubleClick(row.original)}>
          {row.original.tone ? (
            <Badge
              variant={
                row.original.tone === 'Aggressive'
                  ? 'destructive'
                  : row.original.tone === 'Professional'
                    ? 'outline'
                    : 'default'
              }
            >
              {t(row.original.tone.toLowerCase(), { defaultValue: row.original.tone })}
            </Badge>
          ) : (
            '-'
          )}
        </div>
      ),
    },
    {
      header: t('knowledge_level', { defaultValue: 'Knowledge' }),
      accessorKey: 'knowledge_level',
      cell: ({ row }) => (
        <div data-test="persona-row-knowledge" onDoubleClick={() => handleRowDoubleClick(row.original)}>
          {row.original.knowledge_level ? (
            <Badge
              variant={
                row.original.knowledge_level === 'Expert'
                  ? 'secondary'
                  : 'default'
              }
            >
              {t(row.original.knowledge_level.toLowerCase(), { defaultValue: row.original.knowledge_level })}
            </Badge>
          ) : (
            '-'
          )}
        </div>
      ),
    },
    {
      header: t('emotional_state', { defaultValue: 'emotionalState' }),
      accessorKey: 'emotional_state',
      cell: ({ row }) => (
        <div data-test="persona-row-emotion" onDoubleClick={() => handleRowDoubleClick(row.original)}>
          {row.original.emotional_state ? (
            <Badge
              variant={
                row.original.emotional_state === 'Frustrated'
                  ? 'destructive'
                  : row.original.emotional_state === 'Impatient'
                    ? 'outline'
                    : 'default'
              }
            >
              {t(row.original.emotional_state.toLowerCase(), { defaultValue: row.original.emotional_state })}
            </Badge>
          ) : (
            '-'
          )}
        </div>
      ),
    },
    {
      header: t('behavior_modifiers', { defaultValue: 'modifiers' }),
      accessorKey: 'behavior_modifiers',
      cell: ({ row }: { row: Row<Persona> }) => (
        <div
          className="flex flex-wrap gap-1"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          {Array.isArray(row.original.behavior_modifiers)
            ? row.original.behavior_modifiers.map((mod: string, index) => (
                <Badge key={index} variant="outline">
                  {mod}
                </Badge>
              ))
            : null}
        </div>
      ),
    },
    {
      header: t('version', { defaultValue: 'Version' }),
      accessorKey: 'version',
      cell: ({ row }) => (
        <div
          data-test="persona-row-version"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          <span className="text-xs text-muted-foreground">
            {row.original.version}
          </span>
        </div>
      ),
    },
    {
      header: t('created_at', { defaultValue: 'Created At' }),
      accessorKey: 'created_at',
      cell: ({ row }) => (
        <div onDoubleClick={() => handleRowDoubleClick(row.original)}>
          <span className="text-xs text-muted-foreground">
            {formatUtcTimestamp(row.original.created_at, '-')}
          </span>
        </div>
      ),
    },
    {
      header: t('updated_at', { defaultValue: 'Updated At' }),
      accessorKey: 'updated_at',
      cell: ({ row }) => (
        <div onDoubleClick={() => handleRowDoubleClick(row.original)}>
          <span className="text-xs text-muted-foreground">
            {formatUtcTimestamp(row.original.updated_at, '-')}
          </span>
        </div>
      ),
    },
    {
      header: '',
      id: 'actions',
      size: 50,
      enableSorting: false,
      cell: ({ row }) => {
        const persona = row.original;
        if (
          persona.scope === 'personal' &&
          persona.owner_user_id !== currentUserId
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
                  data-test="persona-row-actions-menu"
                  aria-label={t('rowActionsMenuAriaLabel', {
                    name: persona.name,
                    defaultValue: `More options for persona "${persona.name}"`,
                  })}
                >
                  <MoreHorizontal className="size-4" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                {
                  <DropdownMenuItem asChild>
                    <Link
                      href={getPersonaPath(persona.id)}
                      className="flex items-center"
                    >
                      <Pencil className="size-4 mr-2" />{' '}
                      {t('edit', { defaultValue: 'Edit' })}
                    </Link>
                  </DropdownMenuItem>
                }
                {
                  <DropdownMenuItem onClick={() => handleDuplicate(persona)}>
                    <Copy className="size-4 mr-2" />{' '}
                    {t('duplicate', { defaultValue: 'Duplicate' })}
                  </DropdownMenuItem>
                }
                {
                  <DropdownMenuItem
                    onClick={() => handleDelete(persona)}
                    className="text-red-600"
                    data-test="persona-row-delete"
                  >
                    <Trash className="size-4 mr-2" />{' '}
                    {t('delete', { defaultValue: 'Delete' })}
                  </DropdownMenuItem>
                }
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        );
      },
    },
  ];
}
