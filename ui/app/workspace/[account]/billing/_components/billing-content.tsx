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
import { cancelSubscription, changePlan, exportFocus, getPlanPage, listInvoices, subscribe } from '~/lib/billing/billing-client';
import { formatMoney, isBillingMonth, previousMonth, type InvoiceView, type PlanOptionView, type PlanPageView, type TimingChoice, toInvoicesView, toPlanPageView } from '~/lib/billing/billing-wire';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '~/components/ui/table';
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
      <InvoicesCard accountId={accountId} locale={locale} />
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
  const queryClient = useQueryClient();
  const mutation = useMutation({
    mutationFn: async () => {
      if (action.kind === 'cancel') return cancelSubscription(accountId, when, subscriptionId);
      const o = action.option;
      if (view.state === 'none') return void (await subscribe(accountId, o.key, o.version));
      return void (await changePlan(accountId, o.key, o.version, when, subscriptionId));
    },
    onSuccess: onDone,
    // A failure may mean the plan changed meanwhile (a conflict, a change from another tab): the page is read again when it closes.
    onError: () => void queryClient.invalidateQueries({ queryKey: ['billing', accountId] }),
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

// The cost file of one billing month, in the FOCUS format that cost tools read. Nothing is downloaded for a month without billed invoices.
function FocusExportBar({ accountId }: { accountId: string }) {
  const [period, setPeriod] = useState(() => previousMonth(new Date()));
  const [failure, setFailure] = useState<string | null>(null);
  const [empty, setEmpty] = useState(false);
  const download = useMutation({
    mutationFn: () => exportFocus(accountId, period),
    onMutate: () => {
      setFailure(null);
      setEmpty(false);
    },
    onSuccess: (file) => {
      if (!file.rows) {
        setEmpty(true);
        return;
      }
      const url = URL.createObjectURL(new Blob([file.content ?? ''], { type: 'text/csv;charset=utf-8' }));
      const link = document.createElement('a');
      link.href = url;
      link.download = file.filename ?? `robotelos-focus-${period}.csv`;
      link.click();
      URL.revokeObjectURL(url);
    },
    onError: (error) => setFailure(error instanceof Error ? error.message : 'The cost file could not be created.'),
  });
  return (
    <div className="mb-4 flex flex-wrap items-end gap-3" data-test="focus-export">
      <label className="flex flex-col gap-1 text-sm">
        <Trans i18nKey="common:billingPage.focusPeriod" />
        <input
          type="month"
          className="rounded-md border bg-background px-2 py-1"
          value={period}
          onChange={(e) => setPeriod(e.target.value)}
          data-test="focus-period"
        />
      </label>
      <Button size="sm" variant="outline" disabled={!isBillingMonth(period) || download.isPending} onClick={() => download.mutate()} data-test="focus-download">
        <Trans i18nKey="common:billingPage.focusDownload" />
      </Button>
      {empty ? (
        <p className="text-sm text-muted-foreground" data-test="focus-empty">
          <Trans i18nKey="common:billingPage.focusEmpty" />
        </p>
      ) : null}
      {failure ? (
        <p className="text-sm text-destructive" role="alert" data-test="focus-error">
          {failure}
        </p>
      ) : null}
    </div>
  );
}

// The bill preview and the past invoices. The preview is the invoice that is still collecting this period: its figures follow the
// usage and are not final. A workspace without a billing app configured sees a note instead.
function InvoicesCard({ accountId, locale }: { accountId: string; locale: string }) {
  const invoices = useQuery({ queryKey: ['billing-invoices', accountId], queryFn: async () => toInvoicesView(await listInvoices(accountId)), retry: false });
  if (invoices.isLoading) return <Loading />;
  if (invoices.isError || !invoices.data) {
    const status = invoices.error instanceof ControlApiError ? invoices.error.status : 0;
    return (
      <Alert data-test="invoices-error">
        <AlertDescription>
          <Trans i18nKey={status === 400 ? 'common:billingPage.invoicesNotConfigured' : 'common:billingPage.invoicesError'} />
        </AlertDescription>
      </Alert>
    );
  }
  return (
    <Card data-test="billing-invoices">
      <CardHeader>
        <CardTitle>
          <Trans i18nKey="common:billingPage.invoices" />
        </CardTitle>
      </CardHeader>
      <CardContent>
        <FocusExportBar accountId={accountId} />
        {invoices.data.length === 0 ? (
          <p className="text-sm text-muted-foreground" data-test="invoices-empty">
            <Trans i18nKey="common:billingPage.noInvoices" />
          </p>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>
                  <Trans i18nKey="common:billingPage.invoiceNumber" />
                </TableHead>
                <TableHead>
                  <Trans i18nKey="common:billingPage.invoicePeriod" />
                </TableHead>
                <TableHead>
                  <Trans i18nKey="common:billingPage.invoiceStatus" />
                </TableHead>
                <TableHead className="text-right">
                  <Trans i18nKey="common:billingPage.invoiceTotal" />
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {invoices.data.map((i) => (
                <InvoiceRows key={i.id} invoice={i} locale={locale} />
              ))}
            </TableBody>
          </Table>
        )}
      </CardContent>
    </Card>
  );
}

function InvoiceRows({ invoice: i, locale }: { invoice: InvoiceView; locale: string }) {
  return (
    <>
      <TableRow data-test="invoice-row" data-preview={i.preview} data-tone={i.tone}>
        <TableCell className="font-medium">{i.preview ? <Trans i18nKey="common:billingPage.preview" /> : i.number}</TableCell>
        <TableCell className="text-muted-foreground">
          {formatDate(i.periodFrom, locale)} – {formatDate(i.periodTo, locale)}
        </TableCell>
        <TableCell>
          <Badge variant={i.tone === 'attention' ? 'destructive' : 'secondary'}>{i.status}</Badge>
        </TableCell>
        <TableCell className="text-right tabular-nums">{formatMoney(i.total, i.currency, locale)}</TableCell>
      </TableRow>
      {i.lines.map((l, n) => (
        <TableRow key={n} data-test="invoice-line" className="text-sm text-muted-foreground">
          <TableCell colSpan={2} className="pl-8">
            {l.name} ×{l.quantity}
          </TableCell>
          <TableCell />
          <TableCell className="text-right tabular-nums">{formatMoney(l.total, i.currency, locale)}</TableCell>
        </TableRow>
      ))}
      {i.preview ? (
        <TableRow data-test="invoice-preview-note">
          <TableCell colSpan={4} className="text-sm text-muted-foreground">
            <Trans i18nKey="common:billingPage.previewNote" />
          </TableCell>
        </TableRow>
      ) : null}
    </>
  );
}
