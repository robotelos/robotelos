'use client';

import { useEffect, useMemo, useState } from 'react';

import { Check, ChevronRight, Search, Sparkles } from 'lucide-react';

import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '~/components/ui/dialog';
import { Input } from '~/components/ui/input';
import { cn } from '~/lib/utils';

export interface RegistryVersion {
  id: string;
  version: number;
  status?: string | null;
  updatedAt?: string | null;
  previewText?: string | null;
}

export interface RegistryItem<
  TVersion extends RegistryVersion = RegistryVersion,
> {
  id: string;
  name: string;
  description?: string | null;
  versions: TVersion[];
}

interface VersionedEntityRegistryDialogProps<
  TVersion extends RegistryVersion = RegistryVersion,
> {
  title: string;
  description: string;
  triggerLabel: string;
  triggerIcon?: React.ReactNode;
  triggerFullWidth?: boolean;
  triggerClassName?: string;
  selectedVersionIds: string[];
  items: RegistryItem<TVersion>[];
  loading?: boolean;
  selectionMode?: 'single' | 'multiple';
  searchPlaceholder?: string;
  emptyText?: string;
  renderPreview?: (input: {
    item: RegistryItem<TVersion>;
    version: TVersion;
  }) => React.ReactNode;
  renderDetails?: (input: {
    item: RegistryItem<TVersion>;
    version: TVersion;
  }) => React.ReactNode;
  onApplySelection: (selectedVersionIds: string[]) => void;
}

function PromptLikePreview({ content }: { content: string }) {
  const parts = content.split(/(\{\{[^}]+\}\})/g);
  return (
    <div className="text-foreground/90 text-sm leading-7 whitespace-pre-wrap">
      {parts.map((part, idx) => {
        const isVariable = /^\{\{[^}]+\}\}$/.test(part);
        if (isVariable) {
          return (
            <span
              key={`${part}-${idx}`}
              className="text-primary rounded px-1 py-0.5 font-semibold"
            >
              {part}
            </span>
          );
        }
        return <span key={`${part}-${idx}`}>{part}</span>;
      })}
    </div>
  );
}

export function VersionedEntityRegistryDialog<
  TVersion extends RegistryVersion = RegistryVersion,
>({
  title,
  description,
  triggerLabel,
  triggerIcon,
  triggerFullWidth = true,
  triggerClassName,
  selectedVersionIds,
  items,
  loading = false,
  selectionMode = 'single',
  searchPlaceholder = 'Search...',
  emptyText = 'No items found.',
  renderPreview,
  renderDetails,
  onApplySelection,
}: VersionedEntityRegistryDialogProps<TVersion>) {
  const [open, setOpen] = useState(false);
  const [searchQuery, setSearchQuery] = useState('');
  const [expandedItemId, setExpandedItemId] = useState<string | null>(null);
  const [focusedVersionId, setFocusedVersionId] = useState<string | null>(null);
  const [draftSelectionMap, setDraftSelectionMap] = useState<
    Record<string, string>
  >({});

  const versionToItemMap = useMemo(() => {
    const map = new Map<string, string>();
    items.forEach((item) => {
      item.versions.forEach((version) => {
        map.set(version.id, item.id);
      });
    });
    return map;
  }, [items]);

  const filteredItems = useMemo(() => {
    if (!searchQuery.trim()) return items;
    const q = searchQuery.toLowerCase();
    return items.filter((item) => {
      const itemMatch =
        item.name.toLowerCase().includes(q) ||
        (item.description?.toLowerCase().includes(q) ?? false);
      const versionMatch = item.versions.some((version) => {
        const previewMatch =
          version.previewText?.toLowerCase().includes(q) ?? false;
        return previewMatch || `v${version.version}`.includes(q);
      });
      return itemMatch || versionMatch;
    });
  }, [items, searchQuery]);

  useEffect(() => {
    if (!open) return;

    const initialMap = selectedVersionIds.reduce<Record<string, string>>(
      (acc, versionId) => {
        const itemId = versionToItemMap.get(versionId);
        if (itemId) acc[itemId] = versionId;
        return acc;
      },
      {},
    );

    const firstItemId = Object.keys(initialMap)[0] || items[0]?.id || null;
    const firstVersionId =
      (firstItemId ? initialMap[firstItemId] : undefined) ||
      items.find((item) => item.id === firstItemId)?.versions[0]?.id ||
      null;

    // eslint-disable-next-line react-hooks/set-state-in-effect -- re-seeds the draft whenever the dialog opens or its items finish loading while open
    setDraftSelectionMap(initialMap);
    setExpandedItemId(firstItemId);
    setFocusedVersionId(firstVersionId);
  }, [items, open, selectedVersionIds, versionToItemMap]);

  const handleOpenChange = (next: boolean) => {
    setOpen(next);
    if (!next) setSearchQuery('');
  };

  const selectedVersionCount = Object.keys(draftSelectionMap).length;
  const selectedVersionIdsDraft = Object.values(draftSelectionMap);

  const selectedVersion = (() => {
    if (!focusedVersionId) return null;
    for (const item of items) {
      const version = item.versions.find(
        (candidate) => candidate.id === focusedVersionId,
      );
      if (version) return { item, version };
    }
    return null;
  })();

  const handleVersionSelect = (itemId: string, versionId: string) => {
    setFocusedVersionId(versionId);
    setDraftSelectionMap((prev) => {
      if (selectionMode === 'single') {
        return { [itemId]: versionId };
      }
      return {
        ...prev,
        [itemId]: versionId,
      };
    });
  };

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger asChild>
        <Button
          variant="outline"
          className={cn(
            triggerFullWidth ? 'w-full' : 'w-auto',
            'justify-between',
            triggerClassName,
          )}
          size="sm"
        >
          <span className="flex items-center gap-2">
            {triggerIcon}
            {triggerLabel}
          </span>
          {selectedVersionIds.length > 0 ? (
            <Badge variant="secondary" className="font-mono">
              {selectedVersionIds.length} selected
            </Badge>
          ) : null}
        </Button>
      </DialogTrigger>

      <DialogContent className="border-border/80 max-h-[88vh] max-w-6xl overflow-hidden p-0">
        <DialogHeader className="border-border/80 bg-card/70 border-b px-6 py-4">
          <div>
            <DialogTitle className="text-xl">{title}</DialogTitle>
            <DialogDescription className="mt-1">
              {description}
            </DialogDescription>
          </div>
        </DialogHeader>

        <div className="border-border/80 bg-card/40 border-b px-6 py-4">
          <div className="relative">
            <Search className="text-muted-foreground pointer-events-none absolute top-2.5 left-3 h-4 w-4" />
            <Input
              className="pl-9"
              placeholder={searchPlaceholder}
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
            />
          </div>
        </div>

        <div className="divide-border/80 grid h-[560px] grid-cols-[340px_1fr] divide-x">
          <div className="bg-card/30 overflow-y-auto p-3">
            {loading ? (
              <p className="text-muted-foreground px-2 py-4 text-sm">
                Loading registry...
              </p>
            ) : filteredItems.length === 0 ? (
              <p className="text-muted-foreground px-2 py-4 text-sm">
                {emptyText}
              </p>
            ) : (
              <div className="space-y-2">
                {filteredItems.map((item) => {
                  const isExpanded = item.id === expandedItemId;
                  const selectedVersionIdForItem = draftSelectionMap[item.id];
                  const isItemSelected = Boolean(selectedVersionIdForItem);

                  return (
                    <div
                      key={item.id}
                      className={cn(
                        'rounded-xl border p-3 transition-colors',
                        isItemSelected
                          ? 'border-primary/60 bg-primary/5 shadow-sm'
                          : 'border-border/70 bg-card/40 hover:border-primary/40 hover:bg-accent/30',
                      )}
                    >
                      <button
                        type="button"
                        className="hover:bg-accent/40 flex w-full items-start justify-between rounded-md px-1 py-1 text-left transition-colors"
                        onClick={() => {
                          setExpandedItemId((prev) =>
                            prev === item.id ? null : item.id,
                          );
                          const selectedVersion =
                            selectedVersionIdForItem ||
                            item.versions[0]?.id ||
                            null;
                          if (selectedVersion) {
                            setFocusedVersionId(selectedVersion);
                          }
                        }}
                      >
                        <div>
                          <p className="text-sm font-semibold">{item.name}</p>
                          <p className="text-muted-foreground text-xs">
                            {item.versions.length} version
                            {item.versions.length !== 1 ? 's' : ''} available
                          </p>
                        </div>
                        <ChevronRight
                          className={cn(
                            'text-muted-foreground mt-0.5 h-4 w-4 transition-transform',
                            isExpanded ? 'rotate-90' : '',
                          )}
                        />
                      </button>

                      {isExpanded ? (
                        <div className="mt-3 space-y-1.5">
                          {item.versions.map((version) => {
                            const isVersionSelected =
                              selectedVersionIdForItem === version.id;
                            return (
                              <button
                                key={version.id}
                                type="button"
                                onClick={() =>
                                  handleVersionSelect(item.id, version.id)
                                }
                                className={cn(
                                  'flex w-full items-center justify-between rounded-lg px-2 py-2 text-left transition-colors',
                                  isVersionSelected
                                    ? 'bg-primary text-primary-foreground'
                                    : 'hover:bg-accent',
                                )}
                              >
                                <div>
                                  <p className="text-sm font-semibold">
                                    v{version.version}
                                  </p>
                                  {version.status ? (
                                    <p
                                      className={cn(
                                        'text-[11px]',
                                        isVersionSelected
                                          ? 'text-primary-foreground/80'
                                          : 'text-muted-foreground',
                                      )}
                                    >
                                      {version.status}
                                    </p>
                                  ) : null}
                                </div>
                                {isVersionSelected ? (
                                  <Check className="h-4 w-4" />
                                ) : null}
                              </button>
                            );
                          })}
                        </div>
                      ) : null}
                    </div>
                  );
                })}
              </div>
            )}
          </div>

          <div className="bg-card/10 overflow-y-auto p-4">
            {selectedVersion ? (
              <div className="space-y-4">
                <div className="flex items-center justify-between">
                  <p className="text-muted-foreground text-xs font-semibold tracking-[0.18em] uppercase">
                    Live Preview: v{selectedVersion.version.version}
                  </p>
                  <div className="flex items-center gap-2">
                    {selectedVersion.version.status ? (
                      <Badge variant="outline">
                        {selectedVersion.version.status}
                      </Badge>
                    ) : null}
                    <Badge variant="secondary">
                      <Sparkles className="mr-1 h-3 w-3" />
                      Version
                    </Badge>
                  </div>
                </div>

                <div className="border-border/80 bg-card/40 rounded-2xl border p-4">
                  {renderPreview ? (
                    renderPreview(selectedVersion)
                  ) : selectedVersion.version.previewText ? (
                    <PromptLikePreview
                      content={selectedVersion.version.previewText}
                    />
                  ) : (
                    <p className="text-muted-foreground text-sm">
                      No preview available for this version.
                    </p>
                  )}
                </div>

                {renderDetails ? renderDetails(selectedVersion) : null}
              </div>
            ) : (
              <p className="text-muted-foreground text-sm">
                Select a version to preview.
              </p>
            )}
          </div>
        </div>

        <DialogFooter className="border-border/80 bg-card/50 border-t px-6 py-4">
          <DialogClose asChild>
            <Button variant="ghost">Cancel</Button>
          </DialogClose>
          <Button
            onClick={() => {
              onApplySelection(selectedVersionIdsDraft);
              handleOpenChange(false);
            }}
            disabled={selectedVersionCount === 0}
          >
            {selectionMode === 'single' ? 'Select Version' : 'Apply Selection'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
