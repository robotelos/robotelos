'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';

import { Loading } from '~/components/app/loading';
import { Trans } from '~/components/app/trans';
import { Alert, AlertDescription } from '~/components/ui/alert';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '~/components/ui/card';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '~/components/ui/table';
import { ControlApiError } from '@robotelos/control-api';
import { getUsage } from '~/lib/usage/usage-client';
import { formatCredits, formatDate, formatMinutes, toUsageView } from '~/lib/usage/usage-wire';

import { BudgetsCard } from './budgets-card';
import { SplitCard } from './split-card';

// The body of the usage page: the credits used this period against the allowance. The metering service is the source of the
// figures and follows the calls by a few seconds; when it cannot be reached the page says so and shows no figure.
export function UsageContent({ accountId }: { accountId: string }) {
  const { i18n } = useTranslation();
  const usage = useQuery({
    queryKey: ['usage', accountId],
    queryFn: async () => toUsageView(await getUsage(accountId)),
    refetchOnWindowFocus: true,
    refetchInterval: 30_000,
    retry: false,
  });

  if (usage.isLoading) return <Loading />;
  if (usage.isError || !usage.data) {
    const status = usage.error instanceof ControlApiError ? usage.error.status : 0;
    const key = status === 403 ? 'common:usagePage.forbidden' : status === 503 ? 'common:usagePage.unavailable' : 'common:usagePage.loadError';
    return (
      <Alert variant="destructive" data-test="usage-error">
        <AlertDescription>
          <Trans i18nKey={key} />
        </AlertDescription>
      </Alert>
    );
  }
  const v = usage.data;
  const n = (value: number) => formatCredits(value, i18n.language);

  return (
    <div className="flex w-full max-w-3xl flex-col space-y-4">
      {v.state === 'provisioning' ? (
        <Alert data-test="usage-provisioning">
          <AlertDescription>
            <Trans i18nKey="common:usagePage.provisioning" />
          </AlertDescription>
        </Alert>
      ) : (
        <>
          {v.state === 'suspended' ? (
            <Alert variant="destructive" data-test="usage-suspended">
              <AlertDescription>
                <Trans i18nKey="common:usagePage.suspended" values={{ reason: v.suspendedReason }} />
              </AlertDescription>
            </Alert>
          ) : null}
          {v.state === 'exhausted' ? (
            <Alert variant="destructive" data-test="usage-exhausted">
              <AlertDescription>
                <Trans i18nKey="common:usagePage.exhausted" />
              </AlertDescription>
            </Alert>
          ) : null}
          <Card data-test="usage-card" data-state={v.state}>
            <CardHeader>
              <CardTitle>
                <Trans i18nKey="common:usagePage.credits" />
              </CardTitle>
              <CardDescription>
                {v.allowance === null ? (
                  <Trans i18nKey="common:usagePage.noAllowance" />
                ) : (
                  <Trans i18nKey="common:usagePage.allowance" values={{ credits: n(v.allowance) }} />
                )}
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              {v.percentUsed !== null ? (
                <div
                  role="progressbar"
                  aria-label={i18n.t('common:usagePage.used')}
                  aria-valuemin={0}
                  aria-valuemax={100}
                  aria-valuenow={v.percentUsed}
                  className="h-2 w-full overflow-hidden rounded bg-muted"
                  data-test="usage-bar"
                >
                  <div className="h-full bg-primary" style={{ width: `${v.percentUsed}%` }} />
                </div>
              ) : null}
              <dl className="grid grid-cols-3 gap-4">
                <div>
                  <dt className="text-sm text-muted-foreground">
                    <Trans i18nKey="common:usagePage.used" />
                  </dt>
                  <dd className="text-2xl font-semibold" data-test="usage-used">{n(v.used)}</dd>
                </div>
                {v.allowance !== null ? (
                  <div>
                    <dt className="text-sm text-muted-foreground">
                      <Trans i18nKey="common:usagePage.left" />
                    </dt>
                    <dd className="text-2xl font-semibold" data-test="usage-left">{n(v.left)}</dd>
                  </div>
                ) : null}
                {v.over > 0 ? (
                  <div>
                    <dt className="text-sm text-muted-foreground">
                      <Trans i18nKey="common:usagePage.over" />
                    </dt>
                    <dd className="text-2xl font-semibold" data-test="usage-over">{n(v.over)}</dd>
                  </div>
                ) : null}
              </dl>
              {v.periodEnd ? (
                <p className="text-sm text-muted-foreground" data-test="usage-renews">
                  <Trans i18nKey="common:usagePage.renews" values={{ date: formatDate(v.periodEnd, i18n.language) }} />
                </p>
              ) : null}
              <p className="text-sm text-muted-foreground">
                <Trans i18nKey="common:usagePage.delay" />
              </p>
            </CardContent>
          </Card>
          {v.breakdown.length > 0 ? (
            <Card data-test="usage-breakdown">
              <CardHeader>
                <CardTitle>
                  <Trans i18nKey="common:usagePage.breakdown" />
                </CardTitle>
              </CardHeader>
              <CardContent>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>
                        <Trans i18nKey="common:usagePage.trafficClass" />
                      </TableHead>
                      <TableHead>
                        <Trans i18nKey="common:usagePage.member" />
                      </TableHead>
                      <TableHead className="text-right">
                        <Trans i18nKey="common:usagePage.used" />
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {v.breakdown.map((row) => (
                      <TableRow key={`${row.group}/${row.member}`} data-test="usage-breakdown-row">
                        <TableCell>
                          <div className="font-medium">
                            <Trans i18nKey={`common:usagePage.groups.${row.group}`} />
                          </div>
                          <div
                            role="progressbar"
                            aria-label={i18n.t(`common:usagePage.groups.${row.group}`)}
                            aria-valuemin={0}
                            aria-valuemax={100}
                            aria-valuenow={row.percent}
                            className="mt-2 h-1.5 w-full overflow-hidden rounded bg-muted"
                          >
                            <div className="h-full bg-primary" style={{ width: `${row.percent}%` }} />
                          </div>
                        </TableCell>
                        <TableCell className="text-muted-foreground">{row.member || '—'}</TableCell>
                        <TableCell className="text-right tabular-nums">{n(row.credits)}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </CardContent>
            </Card>
          ) : null}
          <SplitCard byEnvironment={v.byEnvironment} byFleet={v.byFleet} />
          {v.voiceMinutes > 0 ? (
            <Card data-test="usage-voice">
              <CardHeader>
                <CardTitle>
                  <Trans i18nKey="common:usagePage.voice" />
                </CardTitle>
              </CardHeader>
              <CardContent className="tabular-nums">
                <Trans i18nKey="common:usagePage.voiceMinutes" values={{ minutes: formatMinutes(v.voiceMinutes, i18n.language) }} />
              </CardContent>
            </Card>
          ) : null}
          <BudgetsCard accountId={accountId} budgets={v.budgets} canManage={v.canManageBudgets} />
        </>
      )}
    </div>
  );
}
