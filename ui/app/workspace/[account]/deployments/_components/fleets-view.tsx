'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { CircleCheck, CircleDashed, WifiOff, type LucideIcon } from 'lucide-react';

import { useParams } from 'next/navigation';

import { Badge } from '~/components/ui/badge';
import { PageBody, PageHeader } from '~/components/app/page';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '~/components/ui/table';
import { cn } from '~/lib/utils';

import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';

import { listAccountFleets } from '../_lib/api';
import { connectionOf, phaseCounts, poolsLine, releasesLine, statusLine, summaryOf, type Connection } from '../_lib/fleets';
import { useLive, useNow } from '../_lib/hooks';
import { t } from '../_lib/i18n';
import { fullTime } from '../_lib/view';
import { ago } from '../_lib/rollout';
import type { ApiFleet } from '../_lib/types';
import { Empty, LiveBar, Skeleton, StaleNote, toneText, useAppLocale } from './shared';

// "Connected" is derived by the control plane from the time of the last sign of life, so it changes with time and not with an
// action of a person. The other screens read again only while something is moving; this one cannot know that from its data,
// so it also reads every 30 seconds while the tab is visible (useLive pauses the timer for a hidden tab). It reads on opening,
// when the tab or the window comes back, and on "Refresh now" as the others do.
const REFRESH_MS = 30_000;

const connection: Record<Connection, { Icon: LucideIcon; tone: 'ok' | 'warn' | 'muted'; word: () => string; variant: 'success' | 'warning' | 'secondary' }> = {
  connected: { Icon: CircleCheck, tone: 'ok', word: () => t('Connected'), variant: 'success' },
  silent: { Icon: WifiOff, tone: 'warn', word: () => t('Not connected'), variant: 'warning' },
  never: { Icon: CircleDashed, tone: 'muted', word: () => t('Never connected'), variant: 'secondary' },
};

export function FleetsView() {
  useAppLocale();
  const { account } = useParams<{ account: string }>();
  const now = useNow(1000);
  const reading = useLive((signal) => listAccountFleets(account, signal), [account], REFRESH_MS, () => true);
  const fleets = reading.data;
  const summary = fleets ? summaryOf(fleets) : null;

  return (
    <>
      <PageHeader
        title={t('Fleets')}
        description={summary ? (summary.total === 0 ? t('The fleets that serve this project.') : summary.text) : t('The fleets that serve this project.')}
        breadcrumbs={<PageBreadcrumbItems items={[{ label: t('Fleets') }]} />}
      />
      <PageBody className="space-y-4">
        <LiveBar readAt={reading.readAt} now={now} onRefresh={reading.refresh} refreshing={reading.refreshing} />
        <StaleNote error={reading.error} readAt={reading.readAt} now={now} />
        {!fleets && !reading.error && <Skeleton rows={3} label={t('Reading fleets')} />}
        {fleets && fleets.length === 0 && (
          <Empty title={t('No fleet is granted to this project')} text={t('A fleet runs your agents. The platform administrator grants fleets to a project; until one is granted, nothing can be deployed here.')} />
        )}
        {fleets && fleets.length > 0 && <FleetTable fleets={fleets} now={now} />}
      </PageBody>
    </>
  );
}

function FleetTable({ fleets, now }: { fleets: ApiFleet[]; now: number }) {
  return (
    <div className="overflow-x-auto rounded-xl border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('Fleet')}</TableHead>
            <TableHead>{t('Class')}</TableHead>
            <TableHead>{t('Connection')}</TableHead>
            <TableHead>{t('Last heard')}</TableHead>
            <TableHead>{t('Agent version')}</TableHead>
            <TableHead>{t('Releases')}</TableHead>
            <TableHead>{t('Pools')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {fleets.map((f) => <FleetRow key={f.id} fleet={f} now={now} />)}
        </TableBody>
      </Table>
    </div>
  );
}

function FleetRow({ fleet, now }: { fleet: ApiFleet; now: number }) {
  const state = connection[connectionOf(fleet)];
  const o = fleet.observation;
  const last = o?.lastSeenTime ?? '';
  const since = o?.firstSeenTime ?? '';
  const degraded = phaseCounts(fleet).some((c) => c.phase === 'Degraded');
  return (
    <TableRow aria-label={`${fleet.name}: ${statusLine(fleet, now)}`}>
      <TableCell className="font-medium">
        {fleet.name}
        {fleet.status === 'disabled' && <small className="text-muted-foreground block text-xs font-normal">{t('disabled by the platform')}</small>}
      </TableCell>
      <TableCell>{fleet.fleetClass === 'prod' ? t('prod') : fleet.fleetClass === 'nonprod' ? t('nonprod') : fleet.fleetClass}</TableCell>
      <TableCell>
        <Badge variant={state.variant} className="gap-1 whitespace-nowrap">
          <state.Icon className="size-3.5" aria-hidden="true" />
          {state.word()}
        </Badge>
        <small className={cn('mt-1 block text-xs', toneText[state.tone])}>{statusLine(fleet, now)}</small>
      </TableCell>
      <TableCell className="whitespace-nowrap">
        {last ? (
          <time dateTime={last} title={`${t('Last sign of life: {time}', { time: fullTime(last) })}${since && state.tone === 'ok' ? ` · ${t('connected since {time}', { time: fullTime(since) })}` : ''}`}>{ago(last, now)}</time>
        ) : <span className="text-muted-foreground">–</span>}
      </TableCell>
      <TableCell>{o?.agentVersion || <span className="text-muted-foreground">–</span>}</TableCell>
      <TableCell className={cn(degraded && toneText.bad)}>{releasesLine(fleet)}</TableCell>
      <TableCell title={t('{n} ready replicas', { n: o?.readyReplicas ?? 0 })}>{poolsLine(fleet)}</TableCell>
    </TableRow>
  );
}
