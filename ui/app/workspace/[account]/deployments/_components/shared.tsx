'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0


import { RefreshCw } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import { cn } from '~/lib/utils';

import { glyph, phaseWord, tone, type Tone } from '../_lib/assess';
import { fleetName, waitingNote } from '../_lib/fleets';
import { ago } from '../_lib/rollout';
import type { ApiFleet } from '../_lib/types';
import { setLocale, t } from '../_lib/i18n';

/**
 * useAppLocale tells the logic of these screens which language the application shows (its `lang` cookie, read by i18next),
 * so that the sentences it builds follow it. The screen re-renders when the language changes, because useTranslation does.
 */
export function useAppLocale() {
  const { i18n } = useTranslation();
  setLocale(i18n.language?.startsWith('de') ? 'de' : 'en');
}

/** The colours of a tone, as the kit's own: text, and a left edge. Colour is never the only signal: a glyph and words come with it. */
export const toneText: Record<Tone, string> = {
  ok: 'text-green-700 dark:text-green-400',
  warn: 'text-orange-700 dark:text-orange-400',
  bad: 'text-red-700 dark:text-red-400',
  info: 'text-primary',
  muted: 'text-muted-foreground',
};
export const toneEdge: Record<Tone, string> = {
  ok: 'border-l-green-500',
  warn: 'border-l-orange-500',
  bad: 'border-l-red-500',
  info: 'border-l-primary',
  muted: 'border-l-border',
};
const badgeVariant = { ok: 'success', warn: 'warning', bad: 'destructive', info: 'info', muted: 'secondary' } as const;

/** badgeWord is the word of a status in the current language; one that is not known is shown as it came. */
export function badgeWord(value: string): string {
  switch (value) {
    case 'Synced': return t('Synced');
    case 'OutOfSync': return t('Out of sync');
    case 'NotDeployed': return t('Not deployed');
    case 'Healthy': return t('Healthy');
    case 'Progressing': return t('Progressing');
    case 'Degraded': return t('Degraded');
    case 'Missing': return t('Missing');
    case 'Unknown': return t('Unknown');
    default: return value;
  }
}

/** StatusBadge is one status word with an icon, so that colour is never the only signal. */
export function StatusBadge({ value, label, title }: { value: string; label?: string; title?: string }) {
  return (
    <Badge variant={badgeVariant[tone(value)]} title={title ?? badgeWord(value)} className="gap-1 whitespace-nowrap">
      <span aria-hidden="true">{glyph(value)}</span>
      {label ?? badgeWord(value)}
    </Badge>
  );
}

export { phaseWord };

/** FleetDots is one dot per fleet, filled when it runs what is wanted, and the same in words so that no one has to guess. */
export function FleetDots({ fleets, directory }: { fleets: { fleetId: string; inSync: boolean }[]; directory?: ApiFleet[] | null }) {
  if (fleets.length === 0) return <span className="text-xs text-muted-foreground">{t('no fleet has reported')}</span>;
  const ready = fleets.filter((f) => f.inSync).length;
  const waiting = waitingNote(fleets, directory);
  return (
    <span className="inline-flex flex-wrap items-center gap-x-2">
      <span aria-hidden="true" className="inline-flex gap-1">
        {fleets.map((f) => (
          <i
            key={f.fleetId}
            title={`${fleetName(directory, f.fleetId)}: ${f.inSync ? t('runs what is wanted') : t('not yet')}`}
            className={cn('size-2.5 rounded-full border-2', f.inSync ? 'border-green-500 bg-green-500' : 'border-orange-500')}
          />
        ))}
      </span>
      <span className="text-xs text-muted-foreground">
        {fleets.length === 1 ? t('{n} of 1 fleet', { n: ready }) : t('{n} of {total} fleets', { n: ready, total: fleets.length })}
        {waiting && ` · ${waiting}`}
      </span>
    </span>
  );
}

/** LiveBar says how old the reading is, and refreshes on demand. */
export function LiveBar(props: { readAt: number; now: number; onRefresh: () => void; refreshing: boolean }) {
  return (
    <div className="flex flex-wrap items-center gap-3 text-sm">
      {/* Not a live region: it changes every second and a screen reader would read it out every time. */}
      <span className="text-muted-foreground">
        {props.readAt ? t('Updated {when}', { when: ago(new Date(props.readAt).toISOString(), props.now) }) : t('Reading…')}
      </span>
      <Button type="button" variant="outline" size="sm" onClick={props.onRefresh} disabled={props.refreshing}>
        <RefreshCw className={cn('size-3.5', props.refreshing && 'animate-spin')} aria-hidden="true" />
        {props.refreshing ? t('Refreshing…') : t('Refresh now')}
      </Button>
    </div>
  );
}

const sentence = (s: string) => (/[.!?]$/.test(s) ? s : `${s}.`);

/** StaleNote tells that the latest read failed and which reading is on screen. */
export function StaleNote({ error, readAt, now }: { error: Error | null; readAt: number; now: number }) {
  if (!error) return null;
  const why = error.message ? ` ${t('Reason: {reason}', { reason: sentence(error.message) })}` : '';
  return (
    <p role="alert" className="border-destructive/50 text-destructive rounded-md border px-3 py-2 text-sm">
      {readAt ? t('Could not refresh. This is the reading from {when}.', { when: ago(new Date(readAt).toISOString(), now) }) : t('Could not read the data.')}
      {why}
    </p>
  );
}

/** Skeleton holds the place of what is being read, so that the page does not jump when it arrives. */
export function Skeleton({ rows = 3, label }: { rows?: number; label: string }) {
  return (
    <div className="grid gap-3" role="status" aria-label={label}>
      {Array.from({ length: rows }, (_, i) => (
        <span key={i} className="bg-muted h-[72px] animate-pulse rounded-xl motion-reduce:animate-none" />
      ))}
    </div>
  );
}

export function Empty({ title, text, children }: { title: string; text: string; children?: React.ReactNode }) {
  return (
    <section className="rounded-xl border border-dashed p-8 text-center">
      <h2 className="text-base font-semibold">{title}</h2>
      <p className="text-muted-foreground mx-auto mt-2 mb-4 max-w-xl text-sm">{text}</p>
      {children}
    </section>
  );
}
