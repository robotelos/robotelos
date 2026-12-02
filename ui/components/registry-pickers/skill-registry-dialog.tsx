'use client';

import { useLayoutEffect, useState } from 'react';

import type { TFunction } from 'i18next';
import { Boxes } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import type { SkillMcpAvailability } from '~/workspace/[account]/agent/_lib/agent-wire';

import {
  RegistryItem,
  RegistryVersion,
  VersionedEntityRegistryDialog,
} from './versioned-entity-registry-dialog';

type SkillVersion = RegistryVersion;
type SkillItem = RegistryItem<SkillVersion>;

interface PreloadedSkill {
  id: string;
  name: string;
  description: string | null;
  versions: Array<{
    id: string;
    version: number;
    status: string;
    instructions: string | null;
    mcpToolCount?: number;
    mcpAvailability?: SkillMcpAvailability;
  }>;
}

interface SkillRegistryDialogProps {
  selectedSkillVersionIds: string[];
  onSkillVersionChange: (skillVersionIds: string[]) => void;
  /** Pre-fetched skills from the server. When provided, skips internal client-side fetch. */
  initialItems?: PreloadedSkill[];
  triggerLabel?: string;
  triggerFullWidth?: boolean;
  triggerClassName?: string;
  title?: string;
  description?: string;
}

function mcpToolsCountLabel(count: number, t?: TFunction<'agent', undefined>) {
  if (t) {
    return t('skillVersionMcpToolsCount', { count });
  }
  return count === 1 ? `${count} Tool` : `${count} Tools`;
}

function skillVersionPreviewText(
  instructions: string | null | undefined,
  mcpToolCount: number | undefined,
  mcpAvailability: SkillMcpAvailability | undefined,
  t?: TFunction<'agent', undefined>,
): string | null {
  const trimmed = instructions?.trim() || null;
  if (typeof mcpToolCount !== 'number') {
    return trimmed;
  }
  const parts: string[] = [];
  if (trimmed) {
    parts.push(trimmed);
  }
  parts.push(mcpToolsCountLabel(mcpToolCount, t));
  if (mcpToolCount > 0) {
    const a = mcpAvailability ?? 'issue';
    parts.push(
      a === 'ready'
        ? t
          ? t('skillMcpPreviewReady')
          : 'MCP OK'
        : t
          ? t('skillMcpPreviewIssue')
          : 'MCP issue',
    );
  }
  return parts.length ? parts.join(' · ') : null;
}

function toSkillItems(
  skills: PreloadedSkill[],
  t?: TFunction<'agent', undefined>,
): SkillItem[] {
  return skills.map((s) => ({
    id: s.id,
    name: s.name,
    description: s.description,
    versions: s.versions.map((v) => ({
      id: v.id,
      version: v.version,
      status: v.status,
      updatedAt: null,
      previewText: skillVersionPreviewText(
        v.instructions,
        v.mcpToolCount,
        v.mcpAvailability,
        t,
      ),
    })),
  }));
}

export function SkillRegistryDialog({
  selectedSkillVersionIds,
  onSkillVersionChange,
  initialItems,
  triggerLabel = 'Manage Skills',
  triggerFullWidth = true,
  triggerClassName,
  title = 'Skill Registry',
  description = 'Select one version per skill to attach to this agent',
}: SkillRegistryDialogProps) {
  const { t } = useTranslation('agent');
  // The server loads the skills (the current version of each is what an agent pins); there is no browser client.
  const [items, setItems] = useState<SkillItem[]>([]);

  useLayoutEffect(() => {
    setItems(toSkillItems(initialItems ?? [], t));
  }, [initialItems, t]);

  return (
    <div className="flex flex-col gap-2">
      <VersionedEntityRegistryDialog
        title={title}
        description={description}
        triggerLabel={triggerLabel}
        triggerFullWidth={triggerFullWidth}
        triggerClassName={triggerClassName}
        triggerIcon={<Boxes className="h-4 w-4" />}
        selectedVersionIds={selectedSkillVersionIds}
        items={items}
        loading={false}
        selectionMode="multiple"
        searchPlaceholder="Search skills by name, description, or version..."
        emptyText="No skills found."
        onApplySelection={onSkillVersionChange}
      />
    </div>
  );
}
