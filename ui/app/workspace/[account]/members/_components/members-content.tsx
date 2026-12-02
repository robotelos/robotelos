'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { Alert, AlertDescription } from '~/components/ui/alert';
import { useMemo } from 'react';
import { Button } from '~/components/ui/button';
import { useQuery } from '@tanstack/react-query';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '~/components/ui/card';
import { PlusCircle } from 'lucide-react';
import { Loading } from '~/components/app/loading';
import { Trans } from '~/components/app/trans';
import { AccountInvitationsTable } from '~/components/team-accounts/account-invitations-table';
import { AccountMembersTable } from '~/components/team-accounts/account-members-table';
import { InviteMembersDialogContainer } from '~/components/team-accounts/invite-members-dialog-container';
import { AccountsApiError, getAccountMembers, getCurrentUser, retryTransient } from '~/lib/accounts/accounts-client';
import { toMembersView } from '~/lib/accounts/accounts-wire';

// The body of the members page: the members card with its invite button, and the pending invitations card.
export function MembersContent({ accountId }: { accountId: string }) {
  const members = useQuery({
    queryKey: ['account-members', accountId],
    queryFn: async () => toMembersView(await getAccountMembers(accountId)),
    refetchOnWindowFocus: false,
    retry: retryTransient,
  });
  const me = useQuery({ queryKey: ['current-user'], queryFn: getCurrentUser, staleTime: 5 * 60_000, refetchOnWindowFocus: false, retry: retryTransient });
  const refresh = useMemo(() => () => void members.refetch(), [members]);

  if (members.isLoading) return <Loading />;
  if (members.isError || !members.data) {
    const notFound = members.error instanceof AccountsApiError && members.error.status === 404;
    return (
      <Alert variant="destructive" data-test={'members-error'}>
        <AlertDescription>
          <Trans i18nKey={notFound ? 'teams:members.notFound' : 'teams:members.loadError'} />
        </AlertDescription>
      </Alert>
    );
  }
  const view = members.data;

  return (
    <div className="flex w-full max-w-4xl flex-col space-y-4 pb-32">
      <Card>
        <CardHeader className="flex flex-row justify-between">
          <div className="flex flex-col space-y-1.5">
            <CardTitle>
              <Trans i18nKey="common:accountMembers" />
            </CardTitle>

            <CardDescription>
              <Trans i18nKey="common:membersTabDescription" />
            </CardDescription>
          </div>

          {view.canManageInvitations ? (
            <InviteMembersDialogContainer accountId={view.accountId} ownRole={view.ownRole} onInvited={refresh}>
              <Button size="sm" data-test="invite-members-form-trigger">
                <PlusCircle className="mr-2 w-4" />

                <span>
                  <Trans i18nKey="teams:inviteMembersButton" />
                </span>
              </Button>
            </InviteMembersDialogContainer>
          ) : null}
        </CardHeader>

        <CardContent>
          <AccountMembersTable members={view.members} currentUserId={me.data?.userId ?? ''} />
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="flex flex-row justify-between">
          <div className="flex flex-col space-y-1.5">
            <CardTitle>
              <Trans i18nKey="teams:pendingInvitesHeading" />
            </CardTitle>

            <CardDescription>
              <Trans i18nKey="teams:pendingInvitesDescription" />
            </CardDescription>
          </div>
        </CardHeader>

        <CardContent>
          <AccountInvitationsTable
            accountId={view.accountId}
            invitations={view.invitations}
            canManage={view.canManageInvitations}
            onChanged={refresh}
          />
        </CardContent>
      </Card>
    </div>
  );
}
