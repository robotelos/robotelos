'use client';

import { useTransition } from 'react';

import { useParams, useRouter } from 'next/navigation';

import { FilePen } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { Button } from '~/components/ui/button';
import { Card, CardContent } from '~/components/ui/card';
import { toast } from 'sonner';

import { reportDeploymentMismatch } from '~/lib/deployment-mismatch';

import { createReleaseFromWorkingDraftAction } from '../_lib/server/actions/create-release-from-working-draft';
import { type WorkingDraftCard } from '../_lib/working-draft-card';

/**
 * The agent's working draft and the one act that turns it into a release
 * (ADR-0067). Saving never makes a release; "Create release" does, once per
 * change, and what it makes is the release that can be deployed.
 */
export function AgentWorkingDraftCard(props: {
  agentId: string;
  card: WorkingDraftCard;
  /** The revision of the draft this page shows: the release is created from it. */
  draftRevision: number;
}) {
  const { t } = useTranslation('agent');
  const router = useRouter();
  const { account } = useParams<{ account: string }>();
  const [pending, startTransition] = useTransition();
  const { card } = props;

  if (card.kind === 'none') return null;

  const create = () =>
    startTransition(async () => {
      try {
        const result = await createReleaseFromWorkingDraftAction(account, {
          agentId: props.agentId,
          draftRevision: props.draftRevision,
        });
        if (!result.success) {
          toast.error(result.message);
          // The page may be behind (someone else released the draft): show what is there now.
          router.refresh();
          return;
        }
        toast.success(
          t('workingDraft.created', {
            version: `v${result.releaseNumber}`,
            defaultValue: `v${result.releaseNumber} created`,
          }),
        );
        router.refresh();
      } catch (error) {
        if (reportDeploymentMismatch(error)) return;
        toast.error(
          error instanceof Error
            ? error.message
            : t('workingDraft.failed', {
                defaultValue: 'Could not create the release',
              }),
        );
      }
    });

  return (
    <Card data-test="agent-working-draft-card">
      <CardContent className="flex flex-wrap items-center gap-3 py-4">
        <FilePen aria-hidden="true" className="text-primary h-5 w-5 shrink-0" />
        <div className="min-w-0 flex-1">
          <p className="font-medium">
            {t('workingDraft.title', { defaultValue: 'Working draft' })}
          </p>
          <p
            className="text-sm text-muted-foreground"
            data-test="agent-working-draft-status"
          >
            {card.kind === 'released'
              ? t('workingDraft.released', {
                  version: `v${card.latestReleaseNumber}`,
                  defaultValue: `Every saved change is in v${card.latestReleaseNumber}.`,
                })
              : card.latestReleaseNumber === null
                ? t('workingDraft.unreleasedFirst', {
                    defaultValue:
                      'Your saved changes are not in a release yet. They are not deployed anywhere.',
                  })
                : t('workingDraft.unreleased', {
                    version: `v${card.latestReleaseNumber}`,
                    defaultValue: `Your saved changes since v${card.latestReleaseNumber} are not in a release yet. They are not deployed anywhere.`,
                  })}
          </p>
        </div>
        {card.kind === 'unreleased' && card.canCreate ? (
          <Button
            type="button"
            size="sm"
            data-test="agent-create-release"
            onClick={create}
            disabled={pending}
          >
            {pending
              ? t('workingDraft.creating', { defaultValue: 'Creating…' })
              : t('workingDraft.create', { defaultValue: 'Create release' })}
          </Button>
        ) : null}
      </CardContent>
    </Card>
  );
}
