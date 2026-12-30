'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { useTranslation } from 'react-i18next';

import { Trans } from '~/components/app/trans';
import { Card, CardContent, CardHeader, CardTitle } from '~/components/ui/card';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '~/components/ui/table';
import { formatCredits, type SplitView } from '~/lib/usage/usage-wire';

// The credits of the period by the environment (dev, stg, prod) and by the fleet the calls ran in. Billing and budgets stay
// per workspace; this only shows where the credits went.
export function SplitCard({ byEnvironment, byFleet }: { byEnvironment: SplitView[]; byFleet: SplitView[] }) {
  const { i18n } = useTranslation();
  if (byEnvironment.length === 0 && byFleet.length === 0) return null;
  return (
    <Card data-test="usage-split">
      <CardHeader>
        <CardTitle>
          <Trans i18nKey="common:usagePage.split" />
        </CardTitle>
      </CardHeader>
      <CardContent className="grid gap-6 md:grid-cols-2">
        <SplitTable dataTest="usage-by-environment" heading="common:usagePage.environment" rows={byEnvironment} language={i18n.language} environment />
        <SplitTable dataTest="usage-by-fleet" heading="common:usagePage.fleet" rows={byFleet} language={i18n.language} />
      </CardContent>
    </Card>
  );
}

function SplitTable(props: { dataTest: string; heading: string; rows: SplitView[]; language: string; environment?: boolean }) {
  if (props.rows.length === 0) return <div />;
  return (
    <Table data-test={props.dataTest}>
      <TableHeader>
        <TableRow>
          <TableHead>
            <Trans i18nKey={props.heading} />
          </TableHead>
          <TableHead className="text-right">
            <Trans i18nKey="common:usagePage.used" />
          </TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {props.rows.map((row) => (
          <TableRow key={row.name} data-test={`${props.dataTest}-row`}>
            <TableCell>
              <div className="font-medium">{props.environment ? <Trans i18nKey={`common:usagePage.environments.${row.name}`} defaults={row.name} /> : row.name}</div>
              <div role="progressbar" aria-label={row.name} aria-valuemin={0} aria-valuemax={100} aria-valuenow={row.percent} className="mt-2 h-1.5 w-full overflow-hidden rounded bg-muted">
                <div className="h-full bg-primary" style={{ width: `${row.percent}%` }} />
              </div>
            </TableCell>
            <TableCell className="text-right tabular-nums">{formatCredits(row.credits, props.language)}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}
