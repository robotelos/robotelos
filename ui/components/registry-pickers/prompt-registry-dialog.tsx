'use client';

import { useEffect, useState } from 'react';

import { FileCode2 } from 'lucide-react';

import { Badge } from '~/components/ui/badge';

import {
  RegistryItem,
  RegistryVersion,
  VersionedEntityRegistryDialog,
} from './versioned-entity-registry-dialog';

type PromptVersion = RegistryVersion;
type PromptItem = RegistryItem<PromptVersion>;

interface PreloadedPrompt {
  id: string;
  name: string;
  description: string | null;
  versions: Array<{
    id: string;
    version: number;
    status: string;
    content: string | null;
  }>;
}

interface PromptRegistryDialogProps {
  selectedPromptVersionId?: string;
  onSelectPromptVersion: (promptVersionId: string) => void;
  /** Pre-fetched prompts from the server. When provided, skips internal client-side fetch. */
  initialItems?: PreloadedPrompt[];
  triggerLabel?: string;
  triggerFullWidth?: boolean;
  triggerClassName?: string;
  title?: string;
  description?: string;
  /** When set to 'personality', only prompts with prompt_type = 'personality' are listed */
  promptType?: 'chat' | 'completion' | 'personality';
}

const HANDLEBARS_KEYWORDS = new Set([
  'if',
  'unless',
  'each',
  'with',
  'lookup',
  'log',
  'else',
  'eq',
  'ne',
  'gt',
  'lt',
  'gte',
  'lte',
  'and',
  'or',
  'not',
  'includes',
  'startsWith',
  'endsWith',
  'default',
  'join',
  'upper',
  'lower',
  'capitalize',
  'formatDate',
  'formatRelative',
  'switch',
  'case',
  'switchDefault',
]);

function extractVariables(content: string): string[] {
  const regex = /\{\{(?:[#/])?\s*(?:\w+\s+)?(?:\(\s*\w+\s+)?([a-zA-Z_][\w.]*)/g;
  const matches = content.matchAll(regex);
  const variables = new Set<string>();

  for (const match of matches) {
    const fullVar = match[1];
    if (fullVar) {
      const varName = fullVar.split('.')[0];
      if (varName && !HANDLEBARS_KEYWORDS.has(varName)) {
        variables.add(varName);
      }
    }
  }

  return Array.from(variables).sort();
}

function toPromptItems(prompts: PreloadedPrompt[]): PromptItem[] {
  return prompts.map((p) => ({
    id: p.id,
    name: p.name,
    description: p.description,
    versions: p.versions.map((v) => ({
      id: v.id,
      version: v.version,
      status: v.status,
      updatedAt: null,
      previewText: v.content,
    })),
  }));
}

export function PromptRegistryDialog({
  selectedPromptVersionId,
  onSelectPromptVersion,
  initialItems,
  triggerLabel = 'Select from Prompt Registry',
  triggerFullWidth = true,
  triggerClassName,
  title = 'Prompt Registry',
  description = 'Select a prompt template and version for your Agent',
  promptType,
}: PromptRegistryDialogProps) {
  // The server loads the prompts (the current version of each is what an agent pins); there is no browser client.
  const [items, setItems] = useState<PromptItem[]>(() =>
    toPromptItems(initialItems ?? []),
  );

  useEffect(() => {
    setItems(toPromptItems(initialItems ?? []));
  }, [initialItems]);

  return (
    <VersionedEntityRegistryDialog
      title={title}
      description={description}
      triggerLabel={triggerLabel}
      triggerFullWidth={triggerFullWidth}
      triggerClassName={triggerClassName}
      triggerIcon={<FileCode2 className="h-4 w-4" />}
      selectedVersionIds={
        selectedPromptVersionId ? [selectedPromptVersionId] : []
      }
      items={items}
      loading={false}
      selectionMode="single"
      searchPlaceholder="Search prompts by name, tag, or version..."
      emptyText="No prompts found."
      renderDetails={({ version }) => {
        const detectedVariables = extractVariables(version.previewText || '');
        return (
          <div className="space-y-2">
            <p className="text-muted-foreground text-xs font-semibold tracking-[0.18em] uppercase">
              Detected Variables
            </p>
            {detectedVariables.length > 0 ? (
              <div className="flex flex-wrap gap-2">
                {detectedVariables.map((variable) => (
                  <Badge
                    key={variable}
                    variant="outline"
                    className="font-mono text-xs"
                  >
                    {variable}
                  </Badge>
                ))}
              </div>
            ) : (
              <p className="text-muted-foreground text-sm">
                No variables detected in this version.
              </p>
            )}
          </div>
        );
      }}
      onApplySelection={(selectedIds) => {
        if (selectedIds[0]) {
          onSelectPromptVersion(selectedIds[0]);
        }
      }}
    />
  );
}
