// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { CaretSortIcon, PersonIcon } from '@radix-ui/react-icons';
import { useEffect, useMemo, useState } from 'react';
import { Trans } from '~/components/app/trans';
import { useParams, useRouter } from 'next/navigation';
import { CreateTeamAccountDialog } from '~/components/team-accounts/create-team-account-dialog';
import { CheckCircle, Plus } from 'lucide-react';
import { Avatar, AvatarFallback } from '~/components/ui/avatar';
import { useTranslation } from 'react-i18next';
import { Button } from '~/components/ui/button';
import { Command, CommandGroup, CommandInput, CommandItem, CommandList, CommandSeparator } from '~/components/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '~/components/ui/popover';
import { Separator } from '~/components/ui/separator';
import { listAccounts, setActiveAccount } from '~/lib/accounts/accounts-client';
import { sortAccounts, workspaceHomePath } from '~/lib/accounts/accounts-wire';
import { cn } from '~/lib/utils';
import type { WorkspaceAccount } from '../_lib/server/load-workspace';

interface SelectorProps {
  accounts: WorkspaceAccount[];
  current: WorkspaceAccount | null;
}

/**
 * The account switcher at the start of the path bar: search, the personal account, the teams
 * and a "create team" button. The frame passes the accounts it loaded; if it had none (the
 * Control API was unreachable during rendering) the browser asks once itself. Choosing an
 * account makes it the active one and opens its first page.
 */
export function WorkspaceAccountSelector({ accounts: given, current: givenCurrent }: SelectorProps) {
  const { t } = useTranslation('teams');
  const router = useRouter();
  const routeAccount = useParams<{ account?: string }>().account ?? '';

  const [open, setOpen] = useState(false);
  const [creating, setCreating] = useState(false);

  const all = useAccountList(given);
  const current = givenCurrent ?? all.find((entry) => entry.id === routeAccount) ?? null;
  const personal = all.filter((entry) => entry.isPersonalAccount);
  const teams = all.filter((entry) => !entry.isPersonalAccount);
  const isCurrent = (id: string) => id === current?.id;

  function choose(id: string) {
    setOpen(false);
    if (isCurrent(id)) return;
    setActiveAccount(id)
      .catch(() => undefined)
      .finally(() => router.push(workspaceHomePath(id)));
  }

  const triggerName = !current ? '…' : current.isPersonalAccount ? t('personalAccount') : current.name;

  return (
    <>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <Button
            data-test="account-selector-trigger"
            role="combobox"
            variant="ghost"
            size="sm"
            aria-label={t('switchAccount')}
            aria-expanded={open}
            className="group min-w-0 max-w-full gap-x-2 px-2 justify-start"
          >
            <span className="flex items-center gap-x-2 max-w-full">
              {current?.isPersonalAccount ? (
                <PersonIcon className="size-5" />
              ) : (
                <Avatar className="size-6 rounded-xs">
                  <AvatarFallback className="rounded-xs group-hover:bg-background">
                    {current?.name ? current.name[0] : ''}
                  </AvatarFallback>
                </Avatar>
              )}
              <span className="font-medium truncate">{triggerName}</span>
            </span>
            <CaretSortIcon className="ml-auto size-4 shrink-0 text-muted-foreground" />
          </Button>
        </PopoverTrigger>

        <PopoverContent
          data-test="account-selector-content"
          className="p-0 w-72"
          align="start"
          collisionPadding={20}
        >
          <Command>
            <CommandInput placeholder={t('searchAccount')} className="h-9" />
            <CommandList>
              {personal.length > 0 && (
                <>
                  <CommandGroup>
                    {personal.map((entry) => (
                      <CommandItem
                        key={entry.id}
                        value={`personal ${entry.id}`}
                        className="shadow-none"
                        onSelect={() => choose(entry.id)}
                      >
                        <PersonIcon className="size-5" />
                        <span className="ml-2">
                          <Trans i18nKey="teams:personalAccount" />
                        </span>
                        <SelectedMark on={isCurrent(entry.id)} />
                      </CommandItem>
                    ))}
                  </CommandGroup>
                  <CommandSeparator />
                </>
              )}

              {teams.length > 0 && (
                <CommandGroup heading={<Trans i18nKey="teams:yourTeams" values={{ teamsCount: teams.length }} />}>
                  {teams.map((entry) => (
                    <TeamRow
                      key={entry.id}
                      team={entry}
                      selected={isCurrent(entry.id)}
                      onChoose={() => choose(entry.id)}
                    />
                  ))}
                </CommandGroup>
              )}
            </CommandList>
          </Command>

          <Separator />

          <div className="p-1">
            <Button
              data-test="create-team-account-trigger"
              variant="ghost"
              size="sm"
              className="w-full text-sm font-normal justify-start"
              onClick={() => {
                setCreating(true);
                setOpen(false);
              }}
            >
              <Plus className="size-4 mr-3" />
              <span>
                <Trans i18nKey="teams:createTeam" />
              </span>
            </Button>
          </div>
        </PopoverContent>
      </Popover>

      <CreateTeamAccountDialog isOpen={creating} setIsOpen={setCreating} />
    </>
  );
}

/** Accounts from the frame, or - when it had none - one fetch from the browser. */
function useAccountList(given: WorkspaceAccount[]): WorkspaceAccount[] {
  const [fetched, setFetched] = useState<WorkspaceAccount[]>([]);
  const hasGiven = given.length > 0;

  useEffect(() => {
    if (hasGiven) return;
    let active = true;
    listAccounts()
      .then((rows) => {
        if (!active) return;
        setFetched(
          rows.map((row) => ({
            id: row.id,
            name: row.name,
            slug: row.slug ?? '',
            isPersonalAccount: row.isPersonalAccount === true,
          })),
        );
      })
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, [hasGiven]);

  return useMemo(() => sortAccounts(hasGiven ? given : fetched), [hasGiven, given, fetched]);
}

function TeamRow(props: { team: WorkspaceAccount; selected: boolean; onChoose: () => void }) {
  const { team, selected, onChoose } = props;

  return (
    <CommandItem
      data-test="account-selector-team"
      data-name={team.name}
      data-slug={team.slug}
      value={`${team.name} ${team.id}`}
      className={cn('group my-1 flex justify-between shadow-none transition-colors', selected && 'bg-muted')}
      onSelect={onChoose}
    >
      <div className="flex items-center">
        <Avatar className="size-6 mr-2 rounded-xs">
          <AvatarFallback className={cn('rounded-xs', selected ? 'bg-background' : 'group-hover:bg-background')}>
            {team.name ? team.name[0] : ''}
          </AvatarFallback>
        </Avatar>
        <span className="max-w-[165px] mr-2 truncate">{team.name}</span>
      </div>
      <SelectedMark on={selected} />
    </CommandItem>
  );
}

function SelectedMark({ on }: { on: boolean }) {
  return <CheckCircle className={cn('ml-auto size-4', on ? 'opacity-100' : 'opacity-0')} />;
}
