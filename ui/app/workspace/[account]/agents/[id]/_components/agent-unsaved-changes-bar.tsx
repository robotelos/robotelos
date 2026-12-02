'use client';

import { CircleDot } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from '~/components/ui/alert-dialog';
import { Button } from '~/components/ui/button';

import { useAgentEditSession } from './agent-edit-session';

/**
 * The one place an agent's unsaved changes are saved or dropped (#1880): it
 * names the pages that hold them and saves all of them at once, whichever
 * page is open. Nothing shows while there is nothing to save.
 */
export function AgentUnsavedChangesBar(props: {
  /** Each menu entry's label, by its id, to name the pages with changes. */
  pageLabels: Record<string, string>;
}) {
  const { t } = useTranslation('agent');
  const session = useAgentEditSession();

  if (session.pages.length === 0) return null;

  const names = session.pages.map((page) => props.pageLabels[page] ?? page);

  return (
    <div
      role="region"
      aria-label={t('unsavedChanges.region')}
      data-test="agent-unsaved-changes-bar"
      className="border-primary/40 bg-primary/5 mb-4 flex flex-wrap items-center gap-3 rounded-md border px-3 py-2 text-sm"
    >
      <CircleDot aria-hidden="true" className="text-primary h-4 w-4 shrink-0" />
      <span className="min-w-0 flex-1">
        {t('unsavedChanges.onPages', {
          count: names.length,
          pages: names.join(', '),
        })}
      </span>
      <div className="flex shrink-0 gap-2">
        <AlertDialog>
          <AlertDialogTrigger asChild>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={session.saving}
              data-test="agent-unsaved-changes-discard"
            >
              {t('unsavedChanges.discard')}
            </Button>
          </AlertDialogTrigger>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>
                {t('unsavedChanges.discardTitle')}
              </AlertDialogTitle>
              <AlertDialogDescription>
                {t('unsavedChanges.discardDescription', {
                  pages: names.join(', '),
                })}
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>{t('unsavedChanges.keep')}</AlertDialogCancel>
              <AlertDialogAction
                onClick={session.discard}
                data-test="agent-unsaved-changes-discard-confirm"
              >
                {t('unsavedChanges.discard')}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
        <Button
          type="button"
          size="sm"
          onClick={session.save}
          disabled={session.saving}
          data-test="agent-unsaved-changes-save"
        >
          {session.saving
            ? t('common:saving', { defaultValue: 'Saving...' })
            : t('unsavedChanges.save')}
        </Button>
      </div>
    </div>
  );
}
