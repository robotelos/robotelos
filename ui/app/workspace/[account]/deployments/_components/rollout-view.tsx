'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { useState, type ReactNode } from 'react';

import Link from 'next/link';
import { useParams } from 'next/navigation';

import { Button } from '~/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '~/components/ui/card';
import { PageBody, PageHeader } from '~/components/app/page';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '~/components/ui/table';
import { cn } from '~/lib/utils';

import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import pathsConfig from '~/config/paths.config';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import { ApiError, loadRolloutScreen, type RolloutScreen } from '../_lib/api';
import { assess } from '../_lib/assess';
import { headlineOf, timelineOf } from '../_lib/headline';
import { useLive, useNow } from '../_lib/hooks';
import { needsPollingRollout } from '../_lib/polling';
import { t } from '../_lib/i18n';
import { ago, countdown, planOf, servingOf, trafficOf, type Plan } from '../_lib/rollout';
import { schedule } from '../_lib/schedule';
import { num } from '../_lib/types';
import { fleetLabel } from '../_lib/fleets';
import { clock, fullTime } from '../_lib/view';
import { Empty, LiveBar, Skeleton, StaleNote, StatusBadge, phaseWord, useAppLocale } from './shared';
import { Steering } from './steering';

const short = (digest: string) => (digest ? digest.replace(/^sha256:/, '').slice(0, 10) : '');

export function RolloutView({ agentId, environment }: { agentId: string; environment: string }) {
  useAppLocale();
  const { account } = useParams<{ account: string }>();
  const base = useWorkspacePath(pathsConfig.app.workspaceDeployments);
  const now = useNow(1000);
  const reading = useLive((signal) => loadRolloutScreen(account, agentId, environment, signal), [account, agentId, environment], 5000, (screen, at) => needsPollingRollout(screen.rollout, at));
  const data = reading.data;
  const notFound = reading.error instanceof ApiError && reading.error.status === 404 && !data;
  const envLabel = data?.environment?.label || environment;
  const agentName = data?.agent.name ?? t('Agent');

  return (
    <>
      <PageHeader
        title={data ? t('{name} in {env}', { name: agentName, env: envLabel }) : t('Rollout')}
        description={t('What is running, what it is doing now, and what you can do about it.')}
        breadcrumbs={<PageBreadcrumbItems items={[{ label: t('Deployments'), href: base }, { label: agentName }, { label: envLabel }]} />}
      />
      <PageBody className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <Link href={base} className="text-muted-foreground hover:text-foreground text-sm">{t('← All deployments')}</Link>
          <LiveBar readAt={reading.readAt} now={now} onRefresh={reading.refresh} refreshing={reading.refreshing} />
        </div>
        <StaleNote error={notFound ? null : reading.error} readAt={reading.readAt} now={now} />
        {notFound && <Empty title={t('Agent not found')} text={t('This agent may have been removed, or it belongs to another Project.')} />}
        {!data && !reading.error && <Skeleton rows={4} label={t('Reading the rollout')} />}
        {data && !data.rollout && <NothingDeployed agent={agentName} environment={environment} />}
        {data?.rollout && <Details screen={data} rollout={data.rollout} agentName={agentName} environment={environment} now={now} accountId={account} onChanged={reading.refresh} />}
      </PageBody>
    </>
  );
}

function NothingDeployed({ agent, environment }: { agent: string; environment: string }) {
  return (
    <Empty title={t('Nothing is deployed to {environment}', { environment })} text={t('Publish a release of {agent} and deploy it here. Until then no conversation in this environment runs it.', { agent })}>
      <Cli lines={['robotelos apply -f rollout.yaml']} note={t('A rollout file names the agent, the environment and the release.')} />
    </Empty>
  );
}

function Panel({ id, title, children, className }: { id: string; title: string; children: ReactNode; className?: string }) {
  return (
    <Card role="region" aria-labelledby={id} className={className}>
      <CardHeader className="pb-2"><CardTitle id={id} className="text-base">{title}</CardTitle></CardHeader>
      <CardContent>{children}</CardContent>
    </Card>
  );
}

function Details({ screen, rollout, agentName, environment, now, accountId, onChanged }: { screen: RolloutScreen; rollout: NonNullable<RolloutScreen['rollout']>; agentName: string; environment: string; now: number; accountId: string; onChanged: () => void }) {
  const a = assess(rollout);
  const plan = planOf(rollout);
  const traffic = trafficOf(rollout);
  const headline = headlineOf(rollout, now, screen.fleets);
  const generation = num(rollout.generation);
  const timeline = timelineOf(screen.revisions, screen.events);
  const promotions = screen.promotions.filter((p) => p.toEnvironment === environment);
  return (
    <>
      <Steering screen={screen} headline={headline} accountId={accountId} environment={environment} onChanged={onChanged} />

      <div className="grid gap-4 lg:grid-cols-2">
        <Panel id="plan-title" title={t('The plan')}>
          <PlanView plan={plan} stable={traffic.stableVersion} candidate={traffic.candidateVersion} when={schedule(rollout)} now={now} />
        </Panel>

        <Panel id="traffic-title" title={t('Who gets what')}>
          <div className="bg-muted my-1.5 flex h-8 overflow-hidden rounded-md" role="img" aria-label={t('New conversations: release {s} {sp}%, release {c} {cp}%', { s: traffic.stableVersion, sp: traffic.stablePercent, c: traffic.candidateVersion, cp: traffic.candidatePercent })}>
            <div className="grid min-w-0 place-items-center overflow-hidden bg-slate-600 text-xs font-bold text-white" style={{ width: `${traffic.stablePercent}%` }}><span>v{traffic.stableVersion} · {traffic.stablePercent}%</span></div>
            {traffic.candidateVersion > 0 && <div className="grid min-w-0 place-items-center overflow-hidden bg-primary text-xs font-bold text-primary-foreground" style={{ width: `${traffic.candidatePercent}%` }}><span>{traffic.candidatePercent > 12 ? `v${traffic.candidateVersion} · ${traffic.candidatePercent}%` : `${traffic.candidatePercent}%`}</span></div>}
          </div>
          <p className="text-sm text-muted-foreground">
            {traffic.candidateVersion > 0
              ? `${traffic.match
                ? t('Of new conversations that match “{match}”, {p}% get v{c}; all others get the stable release.', { match: traffic.match, p: traffic.candidatePercent, c: traffic.candidateVersion })
                : t('Of new conversations, {p}% get v{c}.', { p: traffic.candidatePercent, c: traffic.candidateVersion })} `
              : `${t('Every new conversation gets the stable release.')} `}
            {t('A conversation keeps the release it started on.')}
          </p>
        </Panel>
      </div>

      <Panel id="fleets-title" title={t('Fleets')}>
        {a.fleets.length === 0 ? <p className="text-sm text-muted-foreground">{t('No fleet has reported yet. Until one does, nothing confirms that this release runs.')}</p> : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('Fleet')}</TableHead><TableHead>{t('Status')}</TableHead><TableHead>{t('Serving')}</TableHead><TableHead>{t('Message')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {a.fleets.map((f) => {
                const serving = servingOf(f, rollout);
                return (
                  <TableRow key={f.fleetId}>
                    <TableCell className="font-medium">{fleetLabel(screen.fleets, f.fleetId)}</TableCell>
                    <TableCell><StatusBadge value={f.phase === 'Ready' ? 'Healthy' : f.phase === 'Degraded' ? 'Degraded' : 'Progressing'} label={phaseWord(f.phase)} /></TableCell>
                    <TableCell className={cn(!serving.ok && 'font-semibold text-orange-700 dark:text-orange-400')}><span aria-hidden="true">{serving.ok ? '✔' : '!'} </span>{serving.text}</TableCell>
                    <TableCell>{f.message || <span className="text-muted-foreground">–</span>}</TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        )}
      </Panel>

      {promotions.length > 0 && (
        <Panel id="promo-title" title={t('Promotions into {environment}', { environment })}>
          <ul className="divide-y text-sm">
            {promotions.map((p) => (
              <li key={p.id} className="py-2">
                <b>v{p.version}</b> {t('from {env}', { env: p.fromEnvironment || '–' })} · <span className="bg-muted rounded-md px-1.5 py-0.5 text-xs font-semibold">{p.state.replace(/_/g, ' ')}</span>
                {p.approvalsNeeded ? ` · ${t('{n} of {total} approvals', { n: p.approvals ?? 0, total: p.approvalsNeeded })}` : ''}
                {p.failureReason ? <span className="text-muted-foreground"> · {p.failureReason}</span> : null}
              </li>
            ))}
          </ul>
        </Panel>
      )}

      <Panel id="activity-title" title={t('What happened')}>
        {timeline.length === 0 ? <p className="text-sm text-muted-foreground">{t('Nothing is recorded yet.')}</p> : (
          <ol className="divide-y text-sm">
            {timeline.map((i) => (
              <li key={i.id} className="grid gap-x-3 py-2 sm:grid-cols-[6rem_1fr]">
                <time className="text-muted-foreground" dateTime={i.at} title={fullTime(i.at)}>{ago(i.at, now)}</time>
                <span>{i.text}</span>
              </li>
            ))}
          </ol>
        )}
      </Panel>

      <details className="rounded-xl border p-4">
        <summary className="cursor-pointer text-sm font-semibold">{t('Technical details')}</summary>
        <dl className="mt-3 grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1.5 text-sm">
          <dt className="text-muted-foreground">{t('Fleet phase')}</dt><dd>{rollout.status.phase || '–'}</dd>
          <dt className="text-muted-foreground">{t('Change number')}</dt><dd>{t('{g} (every fleet has confirmed up to {o})', { g: generation, o: num(rollout.status.observedGeneration) })}</dd>
          <dt className="text-muted-foreground">{t('Stable release')}</dt><dd>v{traffic.stableVersion}{rollout.status.previousVersion ? `, ${t('before it v{v}', { v: rollout.status.previousVersion })}` : ''} · <code className="bg-muted rounded px-1.5 text-xs">{short(rollout.status.digest)}</code></dd>
          <dt className="text-muted-foreground">{t('Degraded for at most')}</dt><dd>{screen.environment?.progressDeadlineSeconds ? t('{n} s before the rollout fails', { n: screen.environment.progressDeadlineSeconds }) : '–'}</dd>
          <dt className="text-muted-foreground">{t('MCP connections')}</dt><dd>{rollout.spec.connections?.length ? rollout.spec.connections.map((c) => t('{server}: binding version {v} ({scope})', { server: c.server, v: c.bindingVersion, scope: c.scope })).join(' · ') : '–'}</dd>
        </dl>
      </details>

      <details className="rounded-xl border p-4">
        <summary className="cursor-pointer text-sm font-semibold">{t('Use the terminal instead')}</summary>
        <div className="mt-3">
          <Cli
            lines={[
              `robotelos get rollout ${agentName}/${environment}`,
              ...(plan.kind === 'canary' ? [`robotelos advance rollout ${agentName}/${environment} --generation ${generation}`] : []),
              `robotelos get revisions ${agentName}/${environment}`,
            ]}
            note={t('The same actions, for scripts and pipelines.')}
          />
        </div>
      </details>
    </>
  );
}

/** Say is a translated sentence with parts that are shown in their own way, such as a version in bold. Word order is the translation's. */
function Say({ text, with: parts }: { text: string; with: Record<string, ReactNode> }) {
  return <>{t(text).split(/(\{\w+\})/).map((piece, i) => { const name = /^\{(\w+)\}$/.exec(piece)?.[1]; return name && name in parts ? <span key={i}>{parts[name]}</span> : piece; })}</>;
}

function PlanView({ plan, stable, candidate, when, now }: { plan: Plan; stable: number; candidate: number; when: ReturnType<typeof schedule>; now: number }) {
  if (plan.kind === 'none') return <p className="text-sm"><Say text="Only {s} runs here. No rollout is in progress." with={{ s: <b>v{stable}</b> }} /></p>;
  if (plan.kind === 'blueGreen') {
    return (
      <p className="text-sm">
        <Say text="{c} serves only conversations that match {m}. Everyone else gets {s}." with={{ c: <b>v{candidate}</b>, m: <code className="bg-muted rounded px-1.5 text-xs">{plan.match || '–'}</code>, s: <b>v{stable}</b> }} />
        {plan.paused ? ` ${t('It is paused.')}` : ''}
      </p>
    );
  }
  const words = (s: { state: string; pause: string }) =>
    `${s.state === 'done' ? t('Done') : s.state === 'current' ? t('Now') : t('Next')} · ${s.pause ? t('then waits {pause}', { pause: s.pause }) : t('then you decide')}`;
  return (
    <>
      <p className="text-sm"><Say text="{c} is taking traffic from {s} in steps." with={{ c: <b>v{candidate}</b>, s: <b>v{stable}</b> }} />{plan.paused ? ` ${t('The plan is paused.')}` : ''}</p>
      <ol className="mt-3 flex flex-wrap gap-2.5" aria-label={t('Canary steps')}>
        {plan.steps.map((s, i) => (
          <li
            key={i}
            aria-current={s.state === 'current' ? 'step' : undefined}
            className={cn('relative grid min-w-28 flex-1 gap-0.5 rounded-lg border p-3', s.state === 'done' && 'border-emerald-500/50 bg-emerald-500/10', s.state === 'current' && 'border-primary bg-primary/10 ring-2 ring-primary/20')}
          >
            <span aria-hidden="true" className={cn('bg-muted text-muted-foreground absolute top-2 right-2 grid size-5 place-items-center rounded-full text-[11px]', s.state === 'done' && 'bg-emerald-600 text-white', s.state === 'current' && 'bg-primary text-primary-foreground')}>{s.state === 'done' ? '✔' : i + 1}</span>
            <b className="text-xl">{s.percent}%</b>
            <small className="text-xs text-muted-foreground">{words(s)}{s.match ? ` · ${t('only {match}', { match: s.match })}` : ''}</small>
            {when[i]?.startsAt != null && (
              <small className="text-xs text-muted-foreground">
                <time dateTime={new Date(when[i].startsAt!).toISOString()} title={fullTime(when[i].startsAt!)}>{t('Starts about {time}', { time: clock(when[i].startsAt!) })}</time> ({countdown(new Date(when[i].startsAt!).toISOString(), now)})
              </small>
            )}
          </li>
        ))}
      </ol>
    </>
  );
}

function Cli({ lines, note }: { lines: string[]; note: string }) {
  const [copied, setCopied] = useState('');
  return (
    <div className="grid gap-2">
      {lines.map((l) => (
        <div key={l} className="flex items-center justify-between gap-3 rounded-lg bg-slate-900 px-3 py-2">
          <code className="text-sm break-all text-slate-100">{l}</code>
          <Button type="button" size="sm" variant="outline" onClick={() => { void navigator.clipboard?.writeText(l); setCopied(l); window.setTimeout(() => setCopied(''), 1500); }} aria-label={t('Copy: {text}', { text: l })}>
            {copied === l ? t('Copied') : t('Copy')}
          </Button>
        </div>
      ))}
      <p className="text-sm text-muted-foreground">{note}</p>
    </div>
  );
}
