'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { Alert, AlertDescription } from '~/components/ui/alert';
import { useQuery } from '@tanstack/react-query';
import { Button } from '~/components/ui/button';
import { Building } from 'lucide-react';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '~/components/ui/card';
import { Input } from '~/components/ui/input';
import { Label } from '~/components/ui/label';
import { Loading } from '~/components/app/loading';
import { Trans } from '~/components/app/trans';
import { listAccounts, retryTransient } from '~/lib/accounts/accounts-client';
import { RoleBadge } from '~/components/team-accounts/role-badge';

// The cards of TeamAccountSettingsContainer (packages/features/team-accounts/src/components/settings) that the Control API
// can serve. It has no operation that renames a project, sets a logo, deletes it or lets a member leave it, so the name is
// shown read only, with the sentence that says why; the logo and the danger zone are not drawn.
// What the API does tell about the project is its slug, its id and the person's role, shown in the second card.
export function ProjectSettingsContent({ accountId }: { accountId: string }) {
  const accounts = useQuery({ queryKey: ['accounts'], queryFn: listAccounts, refetchOnWindowFocus: false, retry: retryTransient });

  if (accounts.isLoading) return <Loading />;
  const account = accounts.data?.find((a) => a.id === accountId);
  if (accounts.isError || !account) {
    return (
      <Alert variant="destructive" data-test={'settings-error'}>
        <AlertDescription>
          <Trans i18nKey={accounts.isError ? 'teams:members.loadError' : 'teams:members.notFound'} />
        </AlertDescription>
      </Alert>
    );
  }

  return (
    <div className="flex w-full flex-col space-y-4">
      <Card>
        <CardHeader>
          <CardTitle>
            <Trans i18nKey="teams:settings.teamName" />
          </CardTitle>

          <CardDescription>
            <Trans i18nKey="teams:settings.teamNameDescription" />
          </CardDescription>
        </CardHeader>

        <CardContent>
          <div className="flex flex-col space-y-4" data-test={'update-team-account-name-form'}>
            <div className="flex flex-col gap-y-2">
              <Label htmlFor="team-name">
                <Trans i18nKey="teams:teamNameLabel" />
              </Label>

              <div className="relative">
                <Building className="text-muted-foreground absolute top-2.5 left-3 h-4 w-4" aria-hidden="true" />
                <Input id="team-name" data-test={'team-name-input'} className="pl-9" readOnly value={account.name} />
              </div>

            </div>

            <Alert data-test={'rename-unavailable'}>
              <AlertDescription>
                <Trans i18nKey="teams:settings.renameUnavailable" />
              </AlertDescription>
            </Alert>

            <div>
              <Button className="w-full md:w-auto" data-test={'update-team-submit-button'} disabled>
                <Trans i18nKey="teams:updateTeamSubmitLabel" />
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>
            <Trans i18nKey="teams:settings.detailsTitle" />
          </CardTitle>

          <CardDescription>
            <Trans i18nKey="teams:settings.detailsDescription" />
          </CardDescription>
        </CardHeader>

        <CardContent>
          <dl className="grid grid-cols-[max-content_1fr] items-center gap-x-6 gap-y-3 text-sm">
            <dt className="text-muted-foreground">
              <Trans i18nKey="teams:settings.slug" />
            </dt>
            <dd data-test={'project-slug'}>{account.slug}</dd>

            <dt className="text-muted-foreground">
              <Trans i18nKey="teams:settings.identifier" />
            </dt>
            <dd className="font-mono text-xs break-all" data-test={'project-id'}>
              {account.id}
            </dd>

            <dt className="text-muted-foreground">
              <Trans i18nKey="teams:roleLabel" />
            </dt>
            <dd>{account.accountRole ? <RoleBadge role={account.accountRole} /> : '-'}</dd>
          </dl>
        </CardContent>
      </Card>
    </div>
  );
}
