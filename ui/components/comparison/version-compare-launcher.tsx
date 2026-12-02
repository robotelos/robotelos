// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useState, useMemo } from 'react';

import Link from 'next/link';

import { GitCompare } from 'lucide-react';

import { useTranslation } from 'react-i18next';

// Component library.
import { Button } from '~/components/ui/button';

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '~/components/ui/select';

// Where the comparison page lives for an account.
import { createWorkspaceAccountPath } from '~/config/paths.config';

export type VersionCompareRow = {
  id: string;
  version: number;
  /** Text after the em dash in each option, for example the status or visibility. */
  detail: string;
};

export type VersionCompareLauncherProps = {
  accountSlug: string;
  entityId: string;
  /** Route template with an `:id` placeholder, such as `pathsConfig.app.workspaceSkillCompare`. */
  comparePathTemplate: string;
  versions: VersionCompareRow[];
  /** Prefix of the `data-test` ids: `agent-compare` gives `agent-compare-version-1-select`. */
  dataTestPrefix: string;
  /** Block of the common locale used for the wording: agents have releases, other things have versions. */
  labels?: 'versionComparison' | 'releaseComparison';
};

type SlotProps = {
  slot: 1 | 2;
  value: string;
  onChange: (id: string) => void;
  rows: VersionCompareRow[];
  /** Id that cannot be picked again (the one chosen in the other slot). */
  blockedId?: string;
  labels: string;
  dataTestPrefix: string;
};

/** One of the two pickers. */
function VersionSlot({ slot, value, onChange, rows, blockedId, labels, dataTestPrefix }: SlotProps) {
  const { t } = useTranslation('common');

  return (
    <div className="min-w-0 flex-1 space-y-2">
      <label className="text-sm font-medium">{t(`${labels}.selectVersion${slot}Label`)}</label>

      <Select onValueChange={onChange} value={value}>
        <SelectTrigger className="w-full" data-test={`${dataTestPrefix}-version-${slot}-select`}>
          <SelectValue placeholder={t(`${labels}.selectVersionPlaceholder`)} />
        </SelectTrigger>
        <SelectContent>
          {rows.map((row) => (
            <SelectItem key={row.id} value={row.id} disabled={row.id === blockedId}>
              v{row.version} — {row.detail}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}

/** Two pickers and a button that opens the full comparison page of the two chosen versions. */
export function VersionCompareLauncher(props: VersionCompareLauncherProps) {
  const { accountSlug, entityId, comparePathTemplate, versions, dataTestPrefix } = props;
  const labels = props.labels ?? 'versionComparison';
  const { t } = useTranslation('common');

  const [firstId, setFirstId] = useState('');
  const [secondId, setSecondId] = useState('');

  const newestFirst = useMemo(() => [...versions].sort((a, b) => b.version - a.version), [versions]);

  // Only two different versions can be compared.
  const canCompare = Boolean(firstId && secondId && firstId !== secondId);
  const href = canCompare
    ? `${createWorkspaceAccountPath(comparePathTemplate.replace(':id', entityId), accountSlug)}` +
      `?v1=${encodeURIComponent(firstId)}&v2=${encodeURIComponent(secondId)}`
    : undefined;

  if (versions.length < 2) return null;

  const buttonContent = (
    <>
      <GitCompare className="mr-2 h-4 w-4" />
      {t(`${labels}.openFullComparePage`)}
    </>
  );

  return (
    <div className="bg-muted/30 flex flex-col gap-4 rounded-lg border p-4 sm:flex-row sm:items-end">
      <VersionSlot
        slot={1}
        value={firstId}
        onChange={setFirstId}
        rows={newestFirst}
        labels={labels}
        dataTestPrefix={dataTestPrefix}
      />
      <VersionSlot
        slot={2}
        value={secondId}
        onChange={setSecondId}
        rows={newestFirst}
        blockedId={firstId}
        labels={labels}
        dataTestPrefix={dataTestPrefix}
      />

      <div className="shrink-0">
        {href ? (
          <Button asChild>
            <Link href={href}>{buttonContent}</Link>
          </Button>
        ) : (
          <Button type="button" disabled>
            {buttonContent}
          </Button>
        )}
      </div>
    </div>
  );
}
