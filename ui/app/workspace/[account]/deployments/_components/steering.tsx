'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { useState } from 'react';

import { Button } from '~/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '~/components/ui/card';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '~/components/ui/alert-dialog';
import { cn } from '~/lib/utils';

import { actionsFor, explainError, type Action } from '../_lib/actions';
import { ApiError, act, type RolloutScreen } from '../_lib/api';
import { assess } from '../_lib/assess';
import type { Headline } from '../_lib/headline';
import { t } from '../_lib/i18n';
import { num } from '../_lib/types';
import { StatusBadge, toneEdge, toneText } from './shared';

type Outcome = { kind: 'ok' | 'error'; text: string } | null;

const done = (id: Action['id']): string => {
  switch (id) {
    case 'advance': return t('Advanced. Every fleet now has to confirm the new share before the plan can go on.');
    case 'complete': return t('Completed. The candidate is the stable release once every fleet confirms it.');
    case 'pause': return t('Paused. The plan takes no step until you resume.');
    case 'resume': return t('Resumed. The plan continues from the current step.');
    case 'makeStable': return t('Done. The candidate serves every new conversation once every fleet confirms it.');
    case 'abort': return t('Stopped. The stable release serves all new conversations again.');
    case 'stop': return t('Stopped serving. Nothing is served here until a version is applied again.');
    case 'rollback': return t('Going back. The earlier release is assigned again as a new generation.');
  }
};

const mark = { ok: '✔', info: '↻', warn: '!', bad: '✖', muted: '–' } as const;

/**
 * Steering is the top of a rollout: what is going on, the one thing worth doing about it, and every action there is. Each
 * action says what it will do before it is pressed, a hard one asks first, and one the role may not take says why.
 */
export function Steering(props: { screen: RolloutScreen; headline: Headline; accountId: string; environment: string; onChanged: () => void }) {
  const { screen, headline, onChanged } = props;
  const rollout = screen.rollout!;
  const [pending, setPending] = useState<Action | null>(null);
  const [busy, setBusy] = useState(false);
  const [outcome, setOutcome] = useState<Outcome>(null);
  const actions = actionsFor(rollout, screen.environment ?? { name: props.environment, type: '' }, screen.permissions, { accountId: props.accountId });
  const recommended = actions.find((a) => a.id === headline.next) ?? null;
  const a = assess(rollout);
  const rolloutInProgress = rollout.status.candidateVersion > 0;

  async function run(action: Action) {
    setBusy(true);
    setOutcome(null);
    try {
      const answer = (await act(action)) as { status?: { pendingPromotion?: string } } | null;
      const promotion = action.approval ? answer?.status?.pendingPromotion : '';
      setOutcome({ kind: 'ok', text: promotion ? t('Sent for approval as promotion {id}. Nothing changes until it is approved.', { id: promotion }) : done(action.id) });
    } catch (e) {
      setOutcome({ kind: 'error', text: explainError(e instanceof ApiError ? e.status : 0, e instanceof Error ? e.message : '') });
    } finally {
      setBusy(false);
      setPending(null);
      onChanged(); // a refusal because the screen was stale is answered by showing the current state
    }
  }
  const choose = (action: Action) => (action.confirm ? setPending(action) : void run(action));

  return (
    <>
      <section aria-labelledby="hero-title" className={cn('bg-card flex gap-4 rounded-xl border border-l-[6px] p-5', toneEdge[headline.tone])}>
        <span aria-hidden="true" className={cn('bg-muted grid size-9 flex-none place-items-center rounded-full text-lg font-extrabold', toneText[headline.tone])}>{mark[headline.tone]}</span>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-3">
            <h2 id="hero-title" className="text-xl font-semibold tracking-tight">{headline.title}</h2>
            {headline.progress && <span className="bg-muted rounded-md px-2 py-0.5 text-xs font-semibold">{headline.progress}</span>}
          </div>
          {headline.detail && <p className="mt-1.5 max-w-[70ch] text-sm">{headline.detail}</p>}
          {recommended && (
            <div className="mt-4 flex flex-wrap items-start gap-4 border-t pt-4">
              {recommended.disabled ? (
                <p className="text-sm text-muted-foreground">{t('Recommended: {label}.', { label: recommended.label })} {recommended.disabled}</p>
              ) : (
                <>
                  <Button type="button" disabled={busy} onClick={() => choose(recommended)}>{recommended.label}</Button>
                  <p className="max-w-[64ch] text-sm"><b>{t('Recommended.')}</b> {headline.why} {recommended.effect}</p>
                </>
              )}
            </div>
          )}
          <p className="text-muted-foreground mt-4 flex flex-wrap items-center gap-x-5 gap-y-2 text-sm">
            <span title={t('Do the fleets run what you asked for?')} className="inline-flex items-center gap-1.5">
              {t('Fleets')} {rolloutInProgress && a.sync === 'OutOfSync' ? <StatusBadge value="Progressing" label={t('Catching up')} title={a.reason} /> : <StatusBadge value={a.sync} title={a.reason || undefined} />}
            </span>
            <span title={t('Does what runs work?')} className="inline-flex items-center gap-1.5">{t('Health')} <StatusBadge value={a.health} title={a.reason || undefined} /></span>
            {a.reason && !headline.detail.includes(a.reason) && <span>{a.reason}</span>}
          </p>
          {outcome && (
            <p role={outcome.kind === 'error' ? 'alert' : 'status'} className={cn('mt-3 flex items-baseline justify-between gap-3 rounded-md border px-3 py-2 text-sm', outcome.kind === 'error' ? 'border-destructive/50 text-destructive' : 'border-green-500/50 text-green-700 dark:text-green-400')}>
              <span>{outcome.text}</span>
              <button type="button" className="underline" onClick={() => setOutcome(null)} aria-label={t('Dismiss this message')}>{t('Dismiss')}</button>
            </p>
          )}
        </div>
      </section>

      <Card role="region" aria-labelledby="actions-title">
        <CardHeader className="pb-2"><CardTitle id="actions-title" className="text-base">{t('Actions')}</CardTitle></CardHeader>
        <CardContent>
          {actions.length === 0 ? (
            <p className="text-sm text-muted-foreground">{rollout.status.state === 'REVOKED' ? t('This environment no longer serves the agent.') : t('There is nothing to steer: no candidate runs and there is no earlier release to go back to.')}</p>
          ) : (
            <ul className="grid gap-3">
              {actions.map((x) => (
                <li key={x.id} className="grid items-start gap-x-5 gap-y-1.5 md:grid-cols-[minmax(200px,max-content)_1fr]">
                  <Button
                    type="button"
                    variant={x.id === headline.next ? 'default' : x.danger ? 'destructive' : 'outline'}
                    disabled={busy || x.disabled !== ''}
                    onClick={() => choose(x)}
                    aria-describedby={`effect-${x.id}`}
                    className={cn(x.danger && x.id !== headline.next && 'bg-orange-600 text-white hover:bg-orange-600/90')}
                  >
                    {x.label}
                  </Button>
                  <p id={`effect-${x.id}`} className="text-muted-foreground pt-1.5 text-sm">
                    {x.disabled ? x.disabled : x.effect}
                    {x.approval && !x.disabled ? <span className="bg-muted ml-2 rounded-md px-1.5 py-0.5 text-xs font-semibold">{t('needs approval')}</span> : null}
                  </p>
                </li>
              ))}
            </ul>
          )}
        </CardContent>
      </Card>

      <AlertDialog open={pending !== null} onOpenChange={(open) => { if (!open && !busy) setPending(null); }}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{pending ? t('{label}?', { label: pending.label }) : ''}</AlertDialogTitle>
            <AlertDialogDescription asChild>
              <div className="space-y-2">
                <p>{pending?.effect}</p>
                <p>{t('Based on change {g}. If the rollout changes before you confirm, nothing is done.', { g: num(rollout.generation) })}</p>
              </div>
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            {/* The safe answer holds the focus, so that Enter never confirms by accident. */}
            <AlertDialogCancel disabled={busy} autoFocus>{t('Cancel')}</AlertDialogCancel>
            <AlertDialogAction
              disabled={busy}
              className={pending?.danger ? 'bg-orange-600 text-white hover:bg-orange-600/90' : undefined}
              onClick={(e) => { e.preventDefault(); if (pending) void run(pending); }}
            >
              {busy ? t('Working…') : pending?.approval ? t('Send for approval') : t('Confirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
