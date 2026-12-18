'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { useState } from 'react';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';

import { ControlApiError } from '@robotelos/control-api';
import { Trans } from '~/components/app/trans';
import { Alert, AlertDescription } from '~/components/ui/alert';
import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '~/components/ui/card';
import { Input } from '~/components/ui/input';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '~/components/ui/table';
import { getAccountMembers } from '~/lib/accounts/accounts-client';
import { clearMemberBudget, setMemberBudget } from '~/lib/usage/usage-client';
import { type BudgetView, formatCredits } from '~/lib/usage/usage-wire';

// What each member of a workspace for members may use per period, and what each has used. Every kind of use counts, test runs
// included. Owners set and clear a budget; maintainers read. A budget names the version it was read at, so a change made by
// another owner in the meantime is refused and the page reloads instead of overwriting it.
export function BudgetsCard({ accountId, budgets, canManage }: { accountId: string; budgets: BudgetView[]; canManage: boolean }) {
  const { i18n } = useTranslation();
  const queryClient = useQueryClient();
  const [member, setMember] = useState('');
  const [credits, setCredits] = useState('');
  const members = useQuery({ queryKey: ['members', accountId], queryFn: () => getAccountMembers(accountId), retry: false });
  const label = (id: string) => {
    const m = members.data?.members?.find((x) => x.userId === id);
    return m ? (m.displayName || m.email || id) : id;
  };
  const refresh = () => queryClient.invalidateQueries({ queryKey: ['usage', accountId] });
  const set = useMutation({
    mutationFn: async () => {
      const existing = budgets.find((b) => b.member === member);
      await setMemberBudget(accountId, member, Number(credits), existing?.version ?? 0);
    },
    onSuccess: () => {
      setMember('');
      setCredits('');
      void refresh();
    },
    onError: () => void refresh(),
  });
  const clear = useMutation({ mutationFn: (id: string) => clearMemberBudget(accountId, id), onSuccess: () => void refresh() });
  const n = (value: number) => formatCredits(value, i18n.language);
  const valid = member !== '' && credits !== '' && Number.isInteger(Number(credits)) && Number(credits) >= 0;
  const failure = set.error ?? clear.error;
  const status = failure instanceof ControlApiError ? failure.status : 0;

  if (budgets.length === 0 && !canManage) return null;
  return (
    <Card data-test="usage-budgets">
      <CardHeader>
        <CardTitle>
          <Trans i18nKey="common:usagePage.budgets.title" />
        </CardTitle>
        <CardDescription>
          <Trans i18nKey="common:usagePage.budgets.hint" />
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {failure ? (
          <Alert variant="destructive" data-test="usage-budget-error">
            <AlertDescription>
              <Trans i18nKey={status === 409 ? 'common:usagePage.budgets.conflict' : status === 403 ? 'common:usagePage.budgets.forbidden' : 'common:usagePage.budgets.error'} />
            </AlertDescription>
          </Alert>
        ) : null}
        {budgets.length === 0 ? (
          <p className="text-sm text-muted-foreground" data-test="usage-budgets-empty">
            <Trans i18nKey="common:usagePage.budgets.none" />
          </p>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>
                  <Trans i18nKey="common:usagePage.member" />
                </TableHead>
                <TableHead className="text-right">
                  <Trans i18nKey="common:usagePage.used" />
                </TableHead>
                <TableHead className="text-right">
                  <Trans i18nKey="common:usagePage.budgets.budget" />
                </TableHead>
                {canManage ? <TableHead /> : null}
              </TableRow>
            </TableHeader>
            <TableBody>
              {budgets.map((b) => (
                <TableRow key={b.member} data-test="usage-budget-row" data-exhausted={b.exhausted}>
                  <TableCell>
                    <div className="flex items-center gap-2 font-medium">
                      {label(b.member)}
                      {b.exhausted ? (
                        <Badge variant="destructive" data-test="usage-budget-exhausted">
                          <Trans i18nKey="common:usagePage.budgets.exhausted" />
                        </Badge>
                      ) : null}
                    </div>
                    <div
                      role="progressbar"
                      aria-label={label(b.member)}
                      aria-valuemin={0}
                      aria-valuemax={100}
                      aria-valuenow={b.percent}
                      className="mt-2 h-1.5 w-full overflow-hidden rounded bg-muted"
                    >
                      <div className={b.exhausted ? 'h-full bg-destructive' : 'h-full bg-primary'} style={{ width: `${b.percent}%` }} />
                    </div>
                  </TableCell>
                  <TableCell className="text-right tabular-nums">{n(b.used)}</TableCell>
                  <TableCell className="text-right tabular-nums">{n(b.credits)}</TableCell>
                  {canManage ? (
                    <TableCell className="text-right">
                      <Button variant="ghost" size="sm" onClick={() => { setMember(b.member); setCredits(String(b.credits)); }} data-test="usage-budget-edit">
                        <Trans i18nKey="common:usagePage.budgets.edit" />
                      </Button>
                      <Button variant="ghost" size="sm" disabled={clear.isPending} onClick={() => clear.mutate(b.member)} data-test="usage-budget-clear">
                        <Trans i18nKey="common:usagePage.budgets.clear" />
                      </Button>
                    </TableCell>
                  ) : null}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
        {canManage ? (
          <form
            className="flex flex-wrap items-end gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              if (valid) set.mutate();
            }}
            data-test="usage-budget-form"
          >
            <label className="flex flex-col gap-1 text-sm">
              <span className="text-muted-foreground">
                <Trans i18nKey="common:usagePage.member" />
              </span>
              <select
                className="h-9 rounded-md border border-input bg-background px-2 text-sm"
                value={member}
                onChange={(e) => setMember(e.target.value)}
                data-test="usage-budget-member"
              >
                <option value="" />
                {(members.data?.members ?? []).map((m) => (
                  <option key={m.userId} value={m.userId}>
                    {m.displayName || m.email}
                  </option>
                ))}
              </select>
            </label>
            <label className="flex flex-col gap-1 text-sm">
              <span className="text-muted-foreground">
                <Trans i18nKey="common:usagePage.budgets.budget" />
              </span>
              <Input type="number" min={0} step={1} value={credits} onChange={(e) => setCredits(e.target.value)} className="w-32" data-test="usage-budget-credits" />
            </label>
            <Button type="submit" disabled={!valid || set.isPending} data-test="usage-budget-save">
              <Trans i18nKey="common:usagePage.budgets.save" />
            </Button>
          </form>
        ) : null}
      </CardContent>
    </Card>
  );
}
