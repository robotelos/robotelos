'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { useState } from 'react';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';

import { ControlApiError } from '@robotelos/control-api';
import { Loading } from '~/components/app/loading';
import { Trans } from '~/components/app/trans';
import { Alert, AlertDescription } from '~/components/ui/alert';
import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '~/components/ui/card';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '~/components/ui/dialog';
import { cancelSubscription, changePlan, getPlanPage, subscribe } from '~/lib/billing/billing-client';
import { formatMoney, type PlanOptionView, type PlanPageView, type TimingChoice, toPlanPageView } from '~/lib/billing/billing-wire';
import { formatCredits, formatDate } from '~/lib/usage/usage-wire';

type Action = { kind: 'choose'; option: PlanOptionView } | { kind: 'cancel' };

// The body of the plan page: the plan the workspace is on and the plans it can move to, each with what moving changes in fee and
// credits. Owners subscribe, change and cancel; maintainers read. The metering service is the source of truth: when it cannot be
// reached the page says so and offers no change.
export function BillingContent({ accountId }: { accountId: string }) {
  const { i18n } = useTranslation();
  const queryClient = useQueryClient();
  const [action, setAction] = useState<Action | null>(null);
  const page = useQuery({
    queryKey: ['billing', accountId],
    queryFn: async () => toPlanPageView(await getPlanPage(accountId)),
    refetchOnWindowFocus: true,
    retry: false,
  });

  if (page.isLoading) return <Loading />;
  if (page.isError || !page.data) {
    const status = page.error instanceof ControlApiError ? page.error.status : 0;
    const key = status === 403 ? 'common:billingPage.forbidden' : status === 503 ? 'common:billingPage.unavailable' : 'common:billingPage.loadError';
    return (
      <Alert variant="destructive" data-test="billing-error">
        <AlertDescription>
          <Trans i18nKey={key} />
        </AlertDescription>
      </Alert>
    );
  }
  const v = page.data;
  const locale = i18n.language;
  const done = () => {
    setAction(null);
    void queryClient.invalidateQueries({ queryKey: ['billing', accountId] });
  };

  return (
    <div className="flex w-full max-w-5xl flex-col space-y-4">
      <CurrentPlanCard view={v} locale={locale} onCancel={() => setAction({ kind: 'cancel' })} />
      {v.state === 'pending' && v.pending ? (
        <Alert data-test="billing-pending">
          <AlertDescription>
            <Trans i18nKey="common:billingPage.pending" values={{ plan: v.pending.planName, date: formatDate(v.pending.startsAt, locale) }} />
          </AlertDescription>
        </Alert>
      ) : null}
      {!v.canManage ? (
        <Alert data-test="billing-readonly">
          <AlertDescription>
            <Trans i18nKey="common:billingPage.ownersOnly" />
          </AlertDescription>
        </Alert>
      ) : null}
      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3" data-test="billing-options">
        {v.options.map((o) => (
          <OptionCard key={`${o.key}/${o.version}`} option={o} locale={locale} canManage={v.canManage} onChoose={() => setAction({ kind: 'choose', option: o })} />
        ))}
      </div>
      {action ? <ActionDialog accountId={accountId} view={v} action={action} locale={locale} onClose={() => setAction(null)} onDone={done} /> : null}
    </div>
  );
}

function CurrentPlanCard({ view, locale, onCancel }: { view: PlanPageView; locale: string; onCancel: () => void }) {
  const plan = view.currentPlan;
  return (
    <Card data-test="billing-current" data-state={view.state}>
      <CardHeader>
        <CardTitle>
          <Trans i18nKey="common:billingPage.currentPlan" />
        </CardTitle>
        <CardDescription data-test="billing-current-name">
          {view.subscription && plan ? (
            <Trans i18nKey="common:billingPage.onPlan" values={{ plan: plan.name, version: plan.version }} />
          ) : (
            <Trans i18nKey="common:billingPage.noPlan" />
          )}
        </CardDescription>
      </CardHeader>
      {view.subscription && plan ? (
        <CardContent className="space-y-1">
          <p className="text-2xl font-semibold" data-test="billing-current-fee">
            <Trans i18nKey="common:billingPage.perMonth" values={{ price: formatMoney(plan.baseFee, plan.currency, locale) }} />
          </p>
          <p className="text-sm text-muted-foreground">
            <Trans i18nKey="common:billingPage.includes" values={{ credits: formatCredits(plan.includedCredits, locale) }} />
          </p>
          {view.subscription.endsAt ? (
            <p className="text-sm text-muted-foreground" data-test="billing-ends">
              <Trans i18nKey="common:billingPage.endsOn" values={{ date: formatDate(view.subscription.endsAt, locale) }} />
            </p>
          ) : null}
        </CardContent>
      ) : (
        <CardContent>
          <p className="text-sm text-muted-foreground">
            <Trans i18nKey="common:billingPage.noPlanHint" />
          </p>
        </CardContent>
      )}
      {view.subscription && view.canManage && view.state !== 'pending' && !view.subscription.endsAt ? (
        <CardFooter>
          <Button variant="outline" onClick={onCancel} data-test="billing-cancel">
            <Trans i18nKey="common:billingPage.cancelPlan" />
          </Button>
        </CardFooter>
      ) : null}
    </Card>
  );
}

function OptionCard({ option: o, locale, canManage, onChoose }: { option: PlanOptionView; locale: string; canManage: boolean; onChoose: () => void }) {
  return (
    <Card data-test="billing-option" data-plan={o.key} data-kind={o.kind}>
      <CardHeader>
        <CardTitle className="flex items-center justify-between gap-2">
          <span>{o.name}</span>
          {o.current ? (
            <Badge data-test="billing-current-badge">
              <Trans i18nKey="common:billingPage.current" />
            </Badge>
          ) : null}
        </CardTitle>
        {o.description ? <CardDescription>{o.description}</CardDescription> : null}
      </CardHeader>
      <CardContent className="space-y-1">
        <p className="text-2xl font-semibold">
          <Trans i18nKey="common:billingPage.perMonth" values={{ price: formatMoney(o.baseFee, o.currency, locale) }} />
        </p>
        <p className="text-sm text-muted-foreground">
          <Trans i18nKey="common:billingPage.includes" values={{ credits: formatCredits(o.includedCredits, locale) }} />
        </p>
        {o.creditPrice ? (
          <p className="text-sm text-muted-foreground">
            <Trans i18nKey="common:billingPage.beyond" values={{ price: formatMoney(o.creditPrice, o.currency, locale) }} />
          </p>
        ) : null}
        {!o.current && !o.selectable && o.reason ? (
          <p className="text-sm text-destructive" data-test="billing-reason">
            {o.reason}
          </p>
        ) : null}
      </CardContent>
      {!o.current ? (
        <CardFooter>
          <Button onClick={onChoose} disabled={!o.selectable || !canManage} data-test="billing-choose" variant={o.kind === 'downgrade' ? 'outline' : 'default'}>
            <Trans i18nKey={`common:billingPage.kinds.${o.kind}`} />
          </Button>
        </CardFooter>
      ) : null}
    </Card>
  );
}

function deltaText(o: PlanOptionView, locale: string): string {
  const sign = o.feeDelta.direction === 'up' ? '+' : o.feeDelta.direction === 'down' ? '−' : '';
  return `${sign}${formatMoney(o.feeDelta.amount, o.currency, locale)}`;
}

function ActionDialog({ accountId, view, action, locale, onClose, onDone }: { accountId: string; view: PlanPageView; action: Action; locale: string; onClose: () => void; onDone: () => void }) {
  const [when, setWhen] = useState<TimingChoice>('period_end');
  const subscriptionId = view.subscription?.id ?? '';
  const mutation = useMutation({
    mutationFn: async () => {
      if (action.kind === 'cancel') return cancelSubscription(accountId, when, subscriptionId);
      const o = action.option;
      if (view.state === 'none') return void (await subscribe(accountId, o.key, o.version));
      return void (await changePlan(accountId, o.key, o.version, when, subscriptionId));
    },
    onSuccess: onDone,
  });
  const failure = mutation.error instanceof ControlApiError ? mutation.error : null;
  const subscribing = action.kind === 'choose' && view.state === 'none';

  return (
    <Dialog open onOpenChange={(open) => (open ? undefined : onClose())}>
      <DialogContent data-test="billing-dialog">
        <DialogHeader>
          <DialogTitle>
            {action.kind === 'cancel' ? <Trans i18nKey="common:billingPage.cancelTitle" /> : <Trans i18nKey="common:billingPage.confirmTitle" values={{ plan: action.option.name }} />}
          </DialogTitle>
          <DialogDescription>
            {action.kind === 'cancel' ? <Trans i18nKey="common:billingPage.cancelHint" /> : <Trans i18nKey="common:billingPage.confirmHint" />}
          </DialogDescription>
        </DialogHeader>
        {action.kind === 'choose' ? (
          <dl className="grid grid-cols-2 gap-2 text-sm" data-test="billing-preview">
            <dt className="text-muted-foreground">
              <Trans i18nKey="common:billingPage.feeChange" />
            </dt>
            <dd className="text-right font-medium" data-test="billing-preview-fee">
              {deltaText(action.option, locale)}
            </dd>
            <dt className="text-muted-foreground">
              <Trans i18nKey="common:billingPage.creditsChange" />
            </dt>
            <dd className="text-right font-medium" data-test="billing-preview-credits">
              {action.option.creditsDelta > 0 ? '+' : action.option.creditsDelta < 0 ? '−' : ''}
              {formatCredits(Math.abs(action.option.creditsDelta), locale)}
            </dd>
          </dl>
        ) : null}
        {!subscribing ? (
          <fieldset className="space-y-2" data-test="billing-timing">
            <legend className="text-sm font-medium">
              <Trans i18nKey="common:billingPage.when" />
            </legend>
            {(['period_end', 'now'] as const).map((choice) => (
              <label key={choice} className="flex items-start gap-2 text-sm">
                <input type="radio" name="when" value={choice} checked={when === choice} onChange={() => setWhen(choice)} data-test={`billing-when-${choice}`} className="mt-1" />
                <span>
                  <span className="font-medium">
                    <Trans i18nKey={`common:billingPage.timing.${choice}`} />
                  </span>
                  <br />
                  <span className="text-muted-foreground">
                    <Trans i18nKey={`common:billingPage.timing.${choice}Hint`} />
                  </span>
                </span>
              </label>
            ))}
          </fieldset>
        ) : null}
        {failure ? (
          <Alert variant="destructive" data-test="billing-dialog-error">
            <AlertDescription>
              {failure.status === 409 ? <Trans i18nKey="common:billingPage.stale" /> : failure.message}
            </AlertDescription>
          </Alert>
        ) : null}
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={mutation.isPending}>
            <Trans i18nKey="common:billingPage.back" />
          </Button>
          <Button onClick={() => mutation.mutate()} disabled={mutation.isPending} data-test="billing-confirm" variant={action.kind === 'cancel' ? 'destructive' : 'default'}>
            {mutation.isPending ? <Trans i18nKey="common:billingPage.working" /> : action.kind === 'cancel' ? <Trans i18nKey="common:billingPage.cancelConfirm" /> : <Trans i18nKey="common:billingPage.confirm" />}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
