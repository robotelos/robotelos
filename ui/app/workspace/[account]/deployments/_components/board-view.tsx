'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { useEffect, useMemo, useState } from 'react';

import Link from 'next/link';
import { useParams } from 'next/navigation';

import { Button } from '~/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '~/components/ui/card';
import { Input } from '~/components/ui/input';
import { PageBody, PageHeader } from '~/components/app/page';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '~/components/ui/table';
import { cn } from '~/lib/utils';

import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import pathsConfig from '~/config/paths.config';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import { loadBoardInput } from '../_lib/api';
import type { ApiFleet } from '../_lib/types';
import { buildBoard, filters, matches, type Cell, type Filter, type Row } from '../_lib/board';
import { useLive, useNow } from '../_lib/hooks';
import { needsPolling } from '../_lib/polling';
import { getLocale, t } from '../_lib/i18n';
import { boardQuery, parseBoardQuery } from '../_lib/view';
import { Empty, FleetDots, LiveBar, Skeleton, StatusBadge, StaleNote, toneText, useAppLocale } from './shared';

const mark = { ok: '✔', info: '↻', warn: '!', bad: '✖', muted: '–' } as const;
const statTone = { bad: 'text-destructive', info: 'text-primary', warn: 'text-amber-700 dark:text-amber-300', ok: 'text-emerald-700 dark:text-emerald-300' };

export function BoardView() {
  useAppLocale();
  const { account } = useParams<{ account: string }>();
  const base = useWorkspacePath(pathsConfig.app.workspaceDeployments);
  const [filter, setFilter] = useState<Filter>('all');
  const [query, setQuery] = useState('');
  const [view, setView] = useState<'tiles' | 'table'>('tiles');
  const [fromLink, setFromLink] = useState(false);
  const now = useNow(1000);
  // The filter lives in the address, so a reload or a link keeps it: read it once, then keep the address in step.
  useEffect(() => {
    const v = parseBoardQuery(window.location.search);
    setFilter(v.filter); setQuery(v.query); setView(v.view); setFromLink(true);
  }, []);
  useEffect(() => {
    if (!fromLink) return;
    window.history.replaceState(null, '', `${window.location.pathname}${boardQuery({ filter, query, view })}`);
  }, [fromLink, filter, query, view]);

  // Every read is one call per agent and environment, so the board reads less often than a single rollout does.
  const reading = useLive((signal) => loadBoardInput(account, signal), [account], 15000, needsPolling);
  // Built here and not when read, so that the sentences of the board follow the language the moment it changes.
  const board = useMemo(() => (reading.data ? buildBoard(reading.data) : null), [reading.data, getLocale()]);
  const directory = reading.data?.fleets ?? null;
  const rows = board ? board.rows.filter((r) => matches(r, filter, query)) : [];

  const summary = board ? [
    { label: t('Need attention'), value: board.counts.needAttention, unit: t('agents'), filter: 'attention' as Filter, tone: 'bad' as const },
    { label: t('Degraded'), value: board.counts.degraded, unit: t('deployments'), filter: 'degraded' as Filter, tone: 'bad' as const },
    { label: t('Rolling out'), value: board.counts.rollingOut, unit: t('deployments'), filter: 'rolling' as Filter, tone: 'info' as const },
    { label: t('Waiting for approval'), value: board.counts.awaitingApproval, unit: t('deployments'), filter: 'approval' as Filter, tone: 'warn' as const },
    { label: t('Healthy'), value: board.counts.healthy, unit: t('deployments'), filter: 'all' as Filter, tone: 'ok' as const },
  ] : [];

  const href = (agentId: string, env: string) => `${base}/${encodeURIComponent(agentId)}/${encodeURIComponent(env)}`;

  return (
    <>
      <PageHeader
        title={t('Deployments')}
        description={board
          ? (board.counts.agents === 1
            ? t('1 agent · {d} running deployments · the most urgent first', { d: board.counts.deployed })
            : t('{n} agents · {d} running deployments · the most urgent first', { n: board.counts.agents, d: board.counts.deployed }))
          : t('What runs where, and whether it works.')}
        breadcrumbs={<PageBreadcrumbItems items={[{ label: t('Deployments') }]} />}
      />
      <PageBody className="space-y-4">
        <LiveBar readAt={reading.readAt} now={now} onRefresh={reading.refresh} refreshing={reading.refreshing} />
        <StaleNote error={reading.error} readAt={reading.readAt} now={now} />
        {!board && !reading.error && <Skeleton rows={5} label={t('Reading deployments')} />}
        {board && (
          <>
            <section aria-label={t('Summary')} className="grid grid-cols-2 gap-3 md:grid-cols-5">
              {summary.map((s) => (
                <button
                  key={s.label}
                  type="button"
                  onClick={() => setFilter(s.filter)}
                  aria-label={t('{label}: {value} {unit}. Show them.', { label: s.label, value: s.value, unit: s.unit })}
                  className="focus-visible:ring-ring rounded-xl text-left focus-visible:ring-2 focus-visible:outline-hidden"
                >
                  <Card className={cn('hover:border-primary h-full transition-colors', s.value === 0 && 'opacity-70')}>
                    <CardContent className="grid gap-0.5 p-4">
                      <b className={cn('text-2xl leading-tight', s.value === 0 ? 'text-muted-foreground' : statTone[s.tone])}>{s.value}</b>
                      <span className="text-sm font-semibold">{s.label}</span>
                      <small className="text-xs text-muted-foreground">{s.unit}</small>
                    </CardContent>
                  </Card>
                </button>
              ))}
            </section>

            <div className="flex flex-wrap items-center gap-3">
              <div role="group" aria-label={t('Filter')} className="flex flex-wrap gap-1.5">
                {filters.map((f) => (
                  <Button key={f.id} type="button" size="sm" variant={filter === f.id ? 'secondary' : 'outline'} className="rounded-full" aria-pressed={filter === f.id} title={t(f.hint)} onClick={() => setFilter(f.id)}>
                    {t(f.label)}
                  </Button>
                ))}
              </div>
              <Input className="ml-auto w-56" type="search" placeholder={t('Search agents')} aria-label={t('Search agents')} value={query} onChange={(e) => setQuery(e.target.value)} />
              <div role="group" aria-label={t('View')} className="flex gap-1.5">
                <Button type="button" size="sm" variant={view === 'tiles' ? 'secondary' : 'outline'} aria-pressed={view === 'tiles'} onClick={() => setView('tiles')}>{t('Tiles')}</Button>
                <Button type="button" size="sm" variant={view === 'table' ? 'secondary' : 'outline'} aria-pressed={view === 'table'} onClick={() => setView('table')}>{t('Table')}</Button>
              </div>
            </div>

            <details className="text-sm text-muted-foreground">
              <summary className="w-max cursor-pointer">{t('What do these words mean?')}</summary>
              <dl className="mt-2 grid grid-cols-[max-content_1fr] items-center gap-x-4 gap-y-2">
                <dt><StatusBadge value="Synced" /></dt><dd>{t('Every fleet runs what you asked for.')}</dd>
                <dt><StatusBadge value="OutOfSync" /></dt><dd>{t('At least one fleet still runs something else, or has not reported.')}</dd>
                <dt><StatusBadge value="Progressing" label={t('Rolling out')} /></dt><dd>{t('A new release takes a share of conversations in steps. Fleets agreeing is expected to lag a little here.')}</dd>
                <dt><StatusBadge value="Healthy" /></dt><dd>{t('What runs works.')} <StatusBadge value="Degraded" /> {t('means a fleet reports a failure.')}</dd>
              </dl>
            </details>

            {board.environments.length === 0 && <Empty title={t('No environments yet')} text={t('Environments are where agent releases run. Every project gets them from the platform; if none appear, ask your platform administrator.')} />}
            {board.environments.length > 0 && board.rows.length === 0 && (
              <Empty title={t('No agents yet')} text={t('A deployment is an agent release running in an environment. Create an agent and publish a release, then deploy it from here.')}>
                <Button asChild><Link href={`/workspace/${account}/agents`}>{t('Go to agents')}</Link></Button>
              </Empty>
            )}
            {board.rows.length > 0 && rows.length === 0 && (
              <Empty title={t('Nothing matches')} text={t('No agent fits this filter. Clear the filter or the search to see every agent.')}>
                <Button variant="outline" onClick={() => { setFilter('all'); setQuery(''); }}>{t('Show all')}</Button>
              </Empty>
            )}
            {rows.length > 0 && view === 'tiles' && <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">{rows.map((r) => <Tile key={r.agentId} row={r} href={href} directory={directory} />)}</div>}
            {rows.length > 0 && view === 'table' && <AgentTable rows={rows} environments={board.environments} href={href} />}
          </>
        )}
      </PageBody>
    </>
  );
}

/** A candidate that fleets are still taking over is "rolling out", not a fault, so it is not painted as one. */
function CellBadges({ cell }: { cell: Cell }) {
  const rollingOut = cell.rolling && cell.sync !== 'Synced';
  return (
    <>
      {rollingOut ? <StatusBadge value="Progressing" label={t('Rolling out')} title={cell.reason} /> : <StatusBadge value={cell.sync} title={cell.reason || undefined} />}
      <StatusBadge value={cell.health} title={cell.reason || undefined} />
    </>
  );
}

function RollingMark({ cell }: { cell: Cell }) {
  const r = cell.rolling;
  if (!r) return null;
  return (
    <span className="inline-flex items-center gap-2 text-xs text-primary" title={t('Candidate v{v} serves {p}% of matching conversations', { v: r.candidateVersion, p: r.percent })}>
      <span aria-hidden="true" className="bg-muted inline-block h-1.5 w-24 overflow-hidden rounded-full"><i className="block h-full bg-primary" style={{ width: `${r.percent}%` }} /></span>
      <span>
        {r.paused ? `${t('Paused')} · ` : ''}{t('v{v} at {p}%', { v: r.candidateVersion, p: r.percent })}
        {r.steps > 0 ? ` · ${t('step {n} of {total}', { n: Math.min(r.step + 1, r.steps), total: r.steps })}` : ''}
      </span>
    </span>
  );
}

function Tile({ row, href, directory }: { row: Row; href: (agent: string, env: string) => string; directory: ApiFleet[] | null }) {
  return (
    <Card aria-label={row.name} role="article" className={cn(row.verdict.tone === 'bad' && 'border-red-500/60', row.verdict.tone === 'warn' && 'border-orange-500/50')}>
      <CardHeader className="pb-2">
        <div className="flex items-baseline justify-between gap-2">
          <CardTitle className="text-base">{row.name}</CardTitle>
          <span className="text-xs text-muted-foreground">{t('latest v{v}', { v: row.latestVersion || '–' })}</span>
        </div>
        <p className={cn('text-sm font-semibold', toneText[row.verdict.tone])}><span aria-hidden="true">{mark[row.verdict.tone]}</span> {row.verdict.text}</p>
      </CardHeader>
      <CardContent className="p-0">
        <ul className="divide-y">
          {row.cells.map((c) => (
            <li key={c.environment}>
              <Link href={href(row.agentId, c.environment)} aria-label={t('{name} in {env}', { name: row.name, env: c.environment })} className="hover:bg-accent grid grid-cols-[3rem_2.5rem_1fr] items-center gap-x-3 gap-y-1 px-6 py-3">
                <span className="text-muted-foreground text-xs font-bold tracking-wide uppercase">{c.environment}</span>
                {c.deployed ? (
                  <>
                    <span className="font-bold">v{c.version}</span>
                    <span className="flex flex-wrap items-center gap-1.5"><CellBadges cell={c} /><FleetDots fleets={c.fleets} directory={directory} /></span>
                    {c.rolling && <span className="col-span-2 col-start-2"><RollingMark cell={c} /></span>}
                  </>
                ) : <span className="text-muted-foreground col-span-2 text-sm">{c.enabled ? t('Not deployed') : t('Off')}</span>}
              </Link>
            </li>
          ))}
        </ul>
      </CardContent>
    </Card>
  );
}

function AgentTable({ rows, environments, href }: { rows: Row[]; environments: { name: string; label: string }[]; href: (agent: string, env: string) => string }) {
  return (
    <div className="rounded-xl border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('Agent')}</TableHead>
            {environments.map((e) => <TableHead key={e.name}>{e.label || e.name}</TableHead>)}
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((r) => (
            <TableRow key={r.agentId}>
              <TableCell className="font-medium">{r.name}<small className={cn('block text-xs font-normal', toneText[r.verdict.tone])}>{r.verdict.text}</small></TableCell>
              {r.cells.map((c) => (
                <TableCell key={c.environment}>
                  {c.deployed ? (
                    <Link href={href(r.agentId, c.environment)} aria-label={t('{name} in {env}', { name: r.name, env: c.environment })} className="inline-flex flex-wrap items-center gap-1.5">
                      <b>v{c.version}</b> <CellBadges cell={c} /> <RollingMark cell={c} />
                    </Link>
                  ) : <span className="text-muted-foreground">{c.enabled ? '–' : t('Off')}</span>}
                </TableCell>
              ))}
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}
