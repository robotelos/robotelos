'use client';

import { useCallback, useMemo, useState, useTransition } from 'react';

import Link from 'next/link';
import { useParams, useRouter } from 'next/navigation';

import {
  formatTokenCount,
  modelCapabilityLabel,
  parseModelCapabilities,
} from '@robotelos/domain/model-capabilities';
import { type ColumnDef } from '@tanstack/react-table';
import {
  Archive,
  ArchiveRestore,
  CheckCircle2,
  Cpu,
  Edit,
  MoreHorizontal,
  PlusCircle,
  RefreshCw,
  ShieldCheck,
  Trash2,
} from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '~/components/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '~/components/ui/dropdown-menu';
import { DataTable } from '~/components/app/data-table';
import { toast } from 'sonner';
import { TableFilterSelect, TableFilterText, TableFiltersBar, TableFiltersClear } from '~/components/app/table-filters';

import pathsConfig from '~/config/paths.config';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import {
  classifyModelValidationWarning,
  modelValidationWarningLabel,
} from '../_lib/model-validation-warning';
import { AiModelProviderSchema } from '../_lib/schema/ai-model.schema';
import {
  archiveModelAction,
  deleteModelAction,
  discoverModelsAction,
  importModelAction,
  unarchiveModelAction,
  validateModelAction,
  validateModelsAction,
} from '../_lib/server/model-actions';

interface ModelListItem {
  id: string;
  account_id: string;
  name: string;
  provider: string;
  model_id: string;
  auth_strategy: string;
  auth_config_secret_id: string | null;
  is_active: boolean;
  /** The version the row was read at; archive, restore and delete name it as the one they were built on. */
  version: number;
  model_type: string | null;
  dimensions: number | null;
  context_window: number | null;
  max_output_tokens: number | null;
  capabilities: string[];
  validation_status?:
    | 'valid'
    | 'invalid'
    | 'blocked'
    | 'unknown'
    | 'pending'
    | null;
  last_validated_at?: string | null;
  validation_error?: string | null;
  validation_warning?: string | null;
  lifecycle_status?: string;
  created_at: string;
  updated_at: string;
}

interface DiscoveredModel {
  id: string;
  name?: string | null;
  provider: string;
  model_id: string;
  isImported?: boolean;
}

interface ModelListProps {
  data: ModelListItem[];
  page: number;
  pageSize: number;
  pageCount: number;
  total: number;
}

/**
 * Testing a model, syncing the catalog and importing from it call the model provider. The Go platform
 * does not call providers yet, so these controls stay hidden until it does.
 */
const PROVIDER_CALLS_AVAILABLE = false;

export function ModelList({
  data,
  page,
  pageSize,
  pageCount,
  total,
}: ModelListProps) {
  const { t } = useTranslation('models');
  // Owner-only, like the five other asset lists. Read through the hook rather than taken
  // as a prop, so the six lists answer the same question the same way.
  const [isDiscovering, setIsDiscovering] = useState(false);
  const [isDiscoveryOpen, setIsDiscoveryOpen] = useState(false);
  const [discoveredModels, setDiscoveredModels] = useState<DiscoveredModel[]>(
    [],
  );
  const [isImporting, setIsImporting] = useState<string | null>(null);
  const [validatingModelId, setValidatingModelId] = useState<string | null>(
    null,
  );
  const [isValidating, startValidate] = useTransition();
  const router = useRouter();
  const { account } = useParams<{ account: string }>();
  const modelsBasePath = useWorkspacePath(pathsConfig.app.workspaceModels);
  const modelsNewPath = useWorkspacePath(pathsConfig.app.workspaceModelsNew);

  const handleDiscover = async () => {
    setIsDiscovering(true);
    try {
      const discovered = await discoverModelsAction();
      setDiscoveredModels(
        discovered.map((model) => ({
          ...model,
          provider: model.provider ?? 'unknown',
          model_id: model.model_id ?? model.id,
        })),
      );
      setIsDiscoveryOpen(true);
      toast.success(t('syncSuccess'));
      setIsDiscovering(false);
    } catch {
      toast.error(t('syncError'));
      setIsDiscovering(false);
    }
  };

  const handleImport = async (model: DiscoveredModel) => {
    setIsImporting(model.id);
    try {
      await importModelAction({
        name: model.name || model.id,
        provider: model.provider,
        model_id: model.model_id,
      });
      toast.success(t('importSuccess'));
      setDiscoveredModels((prev) =>
        prev.map((item) =>
          item.id === model.id ? { ...item, isImported: true } : item,
        ),
      );
      router.refresh();
      setIsImporting(null);
    } catch {
      toast.error(t('importError'));
      setIsImporting(null);
    }
  };

  const handleArchive = useCallback(
    async (id: string, version: number) => {
      try {
        const { error } = await archiveModelAction(account, id, version);
        if (error) {
          toast.error(error);
          router.refresh();
          return;
        }
        toast.success(
          t('archiveSuccess', {
            defaultValue:
              'Model archived. It is hidden from the list and no longer offered to agents.',
          }),
        );
        router.refresh();
      } catch {
        toast.error(
          t('archiveError', { defaultValue: 'Failed to archive model' }),
        );
      }
    },
    [router, t],
  );

  const handleUnarchive = useCallback(
    async (id: string, version: number) => {
      try {
        const { error } = await unarchiveModelAction(account, id, version);
        if (error) {
          toast.error(error);
          router.refresh();
          return;
        }
        toast.success(
          t('unarchiveSuccess', {
            defaultValue:
              'Model restored. Set it active again to offer it to agents.',
          }),
        );
        router.refresh();
      } catch {
        toast.error(
          t('unarchiveError', { defaultValue: 'Failed to restore model' }),
        );
      }
    },
    [router, t],
  );

  const handleDelete = useCallback(
    async (id: string, version: number) => {
      if (!confirm(t('confirmDelete'))) {
        return;
      }

      try {
        const result = await deleteModelAction(account, id, version);

        if (result.success) {
          toast.success(t('deleteSuccess'));
          router.refresh();
          return;
        }

        // The server returns the reason as data — a thrown message would be
        // redacted to an opaque digest in production.
        if (result.reason === 'in_use_by_agents') {
          toast.warning(result.message, {
            duration: 15000,
            action: {
              label: t('archive', { defaultValue: 'Archive instead' }),
              onClick: () => {
                void handleArchive(id, version);
              },
            },
          });
          return;
        }

        toast.error(result.message || t('deleteError'));
      } catch {
        toast.error(t('deleteError'));
      }
    },
    // handleArchive backs the "Archive instead" action on the refusal toast.
    [handleArchive, router, t],
  );

  const handleValidateModel = useCallback(
    (id: string) => {
      setValidatingModelId(id);
      startValidate(async () => {
        try {
          const validation = await validateModelAction(id);

          if (validation.result.status === 'valid') {
            if (validation.result.warning) {
              // The model works; something downstream of it does not.
              toast.warning(validation.result.warning);
            } else {
              toast.success(
                t('validationModelSuccess', {
                  defaultValue: 'Model validation complete',
                }),
              );
            }
          } else if (validation.result.status === 'blocked') {
            toast.warning(
              validation.result.error ||
                t('validationModelBlocked', {
                  defaultValue: 'Model validation could not run',
                }),
            );
          } else {
            toast.error(
              validation.result.error ||
                t('validationModelError', {
                  defaultValue: 'Model validation failed',
                }),
            );
          }

          router.refresh();
          setValidatingModelId(null);
        } catch {
          toast.error(
            t('validationModelError', {
              defaultValue: 'Model validation failed',
            }),
          );
          setValidatingModelId(null);
        }
      });
    },
    [router, t],
  );

  const columns = useMemo<ColumnDef<ModelListItem>[]>(
    () => [
      {
        header: t('name'),
        accessorKey: 'name',
        cell: ({ row }) => (
          <Link
            href={`${modelsBasePath}/${row.original.id}`}
            className="font-medium hover:underline"
          >
            {row.original.name}
          </Link>
        ),
      },
      {
        header: t('provider'),
        accessorKey: 'provider',
        cell: ({ row }) => (
          <Badge variant="outline" className="capitalize">
            {row.original.provider}
          </Badge>
        ),
      },
      {
        header: t('modelId'),
        accessorKey: 'model_id',
        cell: ({ row }) => (
          <span className="font-mono text-xs">{row.original.model_id}</span>
        ),
      },
      {
        header: t('type', { defaultValue: 'Type' }),
        accessorKey: 'model_type',
        cell: ({ row }) => (
          <Badge variant="outline" className="capitalize">
            {row.original.model_type || 'chat'}
          </Badge>
        ),
      },
      {
        // Context and max-output are one column, not two: they are read
        // together, they are both short, and this table already carries ten
        // columns — three more pushed it into horizontal scroll.
        header: t('modelLimits', { defaultValue: 'Limits' }),
        accessorKey: 'context_window',
        cell: ({ row }) => {
          const context = formatTokenCount(row.original.context_window);
          const maxOut = formatTokenCount(row.original.max_output_tokens);

          if (context === '–' && maxOut === '–') {
            return <span className="text-xs text-muted-foreground">–</span>;
          }

          return (
            <span
              className="font-mono text-xs whitespace-nowrap"
              title={`Context ${context} · max output ${maxOut}`}
            >
              {context}
              <span className="text-muted-foreground"> / </span>
              {maxOut}
            </span>
          );
        },
      },
      {
        header: t('capabilities', { defaultValue: 'Capabilities' }),
        accessorKey: 'capabilities',
        // Not sortable: a set has no useful ordering, and the provider/type
        // filters above already narrow the list.
        enableSorting: false,
        cell: ({ row }) => {
          const capabilities = parseModelCapabilities(
            row.original.capabilities,
          );

          if (capabilities.length === 0) {
            // Undeclared, not "none" — say nothing rather than imply the model
            // supports nothing.
            return <span className="text-xs text-muted-foreground">–</span>;
          }

          // Only the first two chips are shown, with the rest collapsed into a
          // count: a model can declare eleven capabilities, and rendering them
          // all made this the widest column in the table.
          const shown = capabilities.slice(0, 2);
          const hidden = capabilities.length - shown.length;
          const allLabels = capabilities.map(modelCapabilityLabel).join(', ');

          return (
            <div
              className="flex max-w-[11rem] flex-nowrap items-center gap-1"
              title={allLabels}
            >
              {shown.map((capability) => (
                <Badge
                  key={capability}
                  variant="secondary"
                  className="text-[10px] font-normal whitespace-nowrap"
                >
                  {modelCapabilityLabel(capability)}
                </Badge>
              ))}
              {hidden > 0 ? (
                <span className="text-muted-foreground text-[10px] whitespace-nowrap">
                  +{hidden}
                </span>
              ) : null}
            </div>
          );
        },
      },
      {
        header: t('auth'),
        accessorKey: 'auth_strategy',
        cell: ({ row }) => (
          <Badge variant="secondary" className="capitalize">
            {row.original.auth_strategy.replace('_', ' ')}
          </Badge>
        ),
      },
      {
        header: t('status'),
        accessorKey: 'is_active',
        cell: ({ row }) =>
          row.original.is_active ? (
            <Badge className="border-green-500/20 bg-green-500/10 text-green-500 hover:bg-green-500/20">
              {t('active')}
            </Badge>
          ) : row.original.lifecycle_status === 'archived' ? (
            <Badge variant="outline" className="text-muted-foreground">
              {t('archived', { defaultValue: 'Archived' })}
            </Badge>
          ) : (
            <Badge variant="secondary">{t('inactive')}</Badge>
          ),
      },
      {
        header: t('validationStatus', { defaultValue: 'Validation' }),
        id: 'validation_status',
        cell: ({ row }) => (
          <div>
            <div className="flex flex-wrap items-center gap-1">
              {row.original.validation_status === 'valid' && (
                <Badge className="border-emerald-500/20 bg-emerald-500/10 text-emerald-500 hover:bg-emerald-500/20">
                  {t('valid', { defaultValue: 'Valid' })}
                </Badge>
              )}
              {row.original.validation_status === 'invalid' && (
                <Badge className="border-red-500/20 bg-red-500/10 text-red-500 hover:bg-red-500/20">
                  {t('invalid', { defaultValue: 'Invalid' })}
                </Badge>
              )}
              {/* Validation never reached the provider, so the model is
                  unjudged — distinct from a model that answered wrongly. */}
              {row.original.validation_status === 'blocked' && (
                <Badge className="border-amber-500/20 bg-amber-500/10 text-amber-500 hover:bg-amber-500/20">
                  {t('blocked', { defaultValue: 'Blocked' })}
                </Badge>
              )}
              {(!row.original.validation_status ||
                row.original.validation_status === 'unknown') && (
                <Badge variant="secondary">
                  {t('unknown', { defaultValue: 'Unknown' })}
                </Badge>
              )}
              {/* Labelled by what the warning actually is. This badge used to say
                  "Not priced" for every warning, which was fine while pricing was
                  the only kind — then an image model's "not probed" warning made
                  it claim a correctly priced model had no price. */}
              {(() => {
                const kind = classifyModelValidationWarning(
                  row.original.validation_warning,
                );
                if (!kind) {
                  return null;
                }
                return (
                  <Badge className="border-amber-500/20 bg-amber-500/10 text-amber-500 hover:bg-amber-500/20">
                    {t(`modelWarning.${kind}`, {
                      defaultValue: modelValidationWarningLabel(kind),
                    })}
                  </Badge>
                );
              })()}
            </div>
            {(row.original.validation_error ??
              row.original.validation_warning) && (
              <p className="text-muted-foreground mt-1 line-clamp-2 text-xs">
                {row.original.validation_error ??
                  row.original.validation_warning}
              </p>
            )}
          </div>
        ),
      },
      {
        header: '',
        id: 'actions',
        cell: ({ row }) => {
          const isCurrentModelValidating =
            isValidating && validatingModelId === row.original.id;

          return (
            <div className="justify-end flex">
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button variant="ghost" size="icon" disabled={isValidating}>
                    <MoreHorizontal className="size-4" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  {PROVIDER_CALLS_AVAILABLE ? (
                    <DropdownMenuItem
                      disabled={isValidating}
                      onClick={() => handleValidateModel(row.original.id)}
                    >
                      <ShieldCheck
                        className={`mr-2 h-4 w-4 ${
                          isCurrentModelValidating ? 'animate-pulse' : ''
                        }`}
                      />
                      {isCurrentModelValidating
                        ? t('validating', { defaultValue: 'Validating…' })
                        : t('validateModel', { defaultValue: 'Test model' })}
                    </DropdownMenuItem>
                  ) : null}
                  <DropdownMenuItem
                    onClick={() =>
                      router.push(`${modelsBasePath}/${row.original.id}`)
                    }
                  >
                    <Edit className="size-4 mr-2" />
                    {t('edit', { defaultValue: 'Edit' })}
                  </DropdownMenuItem>
                  {row.original.lifecycle_status === 'archived' ? (
                    <DropdownMenuItem
                      onClick={() => handleUnarchive(row.original.id, row.original.version)}
                    >
                      <ArchiveRestore className="size-4 mr-2" />
                      {t('unarchive', { defaultValue: 'Restore' })}
                    </DropdownMenuItem>
                  ) : (
                    <DropdownMenuItem
                      onClick={() => handleArchive(row.original.id, row.original.version)}
                    >
                      <Archive className="size-4 mr-2" />
                      {t('archive', { defaultValue: 'Archive' })}
                    </DropdownMenuItem>
                  )}
                  <DropdownMenuItem
                    className="text-destructive"
                    onClick={() => handleDelete(row.original.id, row.original.version)}
                  >
                    <Trash2 className="size-4 mr-2" />
                    {t('delete', { defaultValue: 'Delete' })}
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          );
        },
      },
    ],
    [
      handleArchive,
      handleDelete,
      handleUnarchive,
      handleValidateModel,
      isValidating,
      modelsBasePath,
      router,
      t,
      validatingModelId,
    ],
  );

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <h2 className="flex items-center gap-2 text-xl font-semibold">
          <Cpu className="h-5 w-5" />
          {t('yourModels')}
        </h2>
        <div className="flex gap-2">
          {PROVIDER_CALLS_AVAILABLE ? (
          <>
          <Button
            variant="outline"
            size="sm"
            onClick={() =>
              startValidate(async () => {
                try {
                  const { results } = await validateModelsAction();
                  const blocked = results.filter(
                    (result) => result.status === 'blocked',
                  ).length;
                  const unpriced = results.filter(
                    (result) => result.warning,
                  ).length;

                  // A run where nothing was tested must not read as success.
                  if (blocked > 0) {
                    toast.warning(
                      t('validationBlockedCount', {
                        count: blocked,
                        defaultValue:
                          '{{count}} model(s) could not be tested — the workspace circuit breaker refused admission.',
                      }),
                    );
                  } else if (unpriced > 0) {
                    toast.warning(
                      t('validationUnpricedCount', {
                        count: unpriced,
                        defaultValue:
                          '{{count}} model(s) work but have no price configured, so their usage cannot be billed.',
                      }),
                    );
                  } else {
                    toast.success(
                      t('validationSuccess', {
                        defaultValue: 'Validation complete',
                      }),
                    );
                  }

                  router.refresh();
                } catch {
                  toast.error(
                    t('validationError', { defaultValue: 'Validation failed' }),
                  );
                }
              })
            }
            disabled={isValidating}
            className="gap-2"
          >
            <ShieldCheck
              className={`h-4 w-4 ${isValidating ? 'animate-pulse' : ''}`}
            />
            {isValidating
              ? t('validating', { defaultValue: 'Validating…' })
              : t('validateAll', { defaultValue: 'Test all models' })}
          </Button>
          <Button
            variant="outline"
            size="sm"
            onClick={handleDiscover}
            disabled={isDiscovering}
            className="gap-2"
          >
            <RefreshCw
              className={`h-4 w-4 ${isDiscovering ? 'animate-spin' : ''}`}
            />
            {t('syncFromVercel')}
          </Button>
          </>
          ) : null}
          <Button size="sm" onClick={() => router.push(modelsNewPath)}>
            {t('addModel')}
          </Button>
        </div>
      </div>

      <TableFiltersBar className="flex flex-col gap-4 md:flex-row">
        <TableFilterText
          paramName="query"
          placeholder={t('search')}
          className="flex-1"
        />
        <TableFilterSelect
          paramName="provider"
          placeholder={t('allProviders')}
          className="w-full md:w-48"
          options={AiModelProviderSchema.options.map((opt) => ({
            value: opt,
            label: opt.charAt(0).toUpperCase() + opt.slice(1),
          }))}
        />
        <TableFilterSelect
          paramName="status"
          placeholder={t('allStatuses')}
          className="w-full md:w-48"
          options={[
            { value: 'active', label: t('active') },
            { value: 'inactive', label: t('inactive') },
          ]}
        />
        <TableFiltersClear paramNames={['query', 'provider', 'status']} />
      </TableFiltersBar>

      <div className="text-muted-foreground flex justify-end text-xs">
        {total} rows
      </div>

      <DataTable
        data={data}
        columns={columns}
        pageIndex={page - 1}
        pageSize={pageSize}
        pageCount={pageCount}
      />

      <Dialog open={isDiscoveryOpen} onOpenChange={setIsDiscoveryOpen}>
        <DialogContent className="flex max-h-[80vh] max-w-4xl flex-col overflow-hidden">
          <DialogHeader>
            <DialogTitle>{t('discoverModels')}</DialogTitle>
            <DialogDescription>{t('discoverDescription')}</DialogDescription>
          </DialogHeader>

          <div className="flex-1 overflow-y-auto pr-2">
            <table className="w-full text-sm">
              <thead>
                <tr>
                  <th className="px-3 py-2 text-left">{t('name')}</th>
                  <th className="px-3 py-2 text-left">{t('provider')}</th>
                  <th className="px-3 py-2 text-left">{t('modelId')}</th>
                  <th className="px-3 py-2 text-right">{t('actions')}</th>
                </tr>
              </thead>
              <tbody>
                {discoveredModels.map((model) => (
                  <tr key={model.id} className="border-t">
                    <td className="px-3 py-2 font-medium">
                      {model.name || model.id}
                    </td>
                    <td className="px-3 py-2 capitalize">{model.provider}</td>
                    <td className="px-3 py-2 font-mono text-xs">
                      {model.model_id}
                    </td>
                    <td className="px-3 py-2 text-right">
                      {model.isImported ? (
                        <Button
                          variant="ghost"
                          size="sm"
                          disabled
                          className="gap-2 text-green-500"
                        >
                          <CheckCircle2 className="size-4" />
                          {t('imported')}
                        </Button>
                      ) : (
                        <Button
                          size="sm"
                          onClick={() => handleImport(model)}
                          disabled={isImporting === model.id}
                          className="gap-2"
                        >
                          <PlusCircle className="size-4" />
                          {t('import')}
                        </Button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}
