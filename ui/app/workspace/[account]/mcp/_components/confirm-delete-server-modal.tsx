'use client';

import { useState, useTransition } from 'react';

import { useRouter } from 'next/navigation';

import { AlertCircle } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { type ActionRefusal, isActionRefusal } from '~/lib/action-refusal';
import { Alert, AlertDescription } from '~/components/ui/alert';
import { Button } from '~/components/ui/button';
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '~/components/ui/dialog';

import {
  archiveMcpServerAction,
  deleteMcpServerAction,
} from '../_lib/server/mcp-server-actions';

/**
 * Deletes a whole MCP server with its tools. The API refuses while a skill
 * version still allows one of its tools (code in_use), and the dialog then
 * says so and offers to archive the server instead: it is hidden and not
 * called, and what uses its tools keeps working as pinned.
 */
export function ConfirmDeleteServerModal({
  account,
  server,
  onOpenChangeAction,
}: {
  account: string;
  server: { id: string; name: string; version: number };
  onOpenChangeAction?: (open: boolean) => void;
}) {
  const { t } = useTranslation('mcp');
  const [open, setOpen] = useState(true);
  const [pending, startTransition] = useTransition();
  const [refusal, setRefusal] = useState<ActionRefusal | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const router = useRouter();

  const handleDelete = () => {
    setRefusal(null);
    setFailure(null);
    startTransition(async () => {
      try {
        const result = await deleteMcpServerAction(account, server.id, server.version);
        // A refusal comes back as data (a thrown message is masked in
        // production builds). Nothing was deleted, and the dialog says why.
        if (isActionRefusal(result)) {
          setRefusal(result);
          return;
        }
        router.refresh();
        // Through the handler, so the parent unmounts the dialog as well.
        handleOpenChange(false);
      } catch (err) {
        setFailure(err instanceof Error ? err.message : 'Unknown error');
      }
    });
  };

  const handleArchiveInstead = () => {
    setRefusal(null);
    setFailure(null);
    startTransition(async () => {
      try {
        const result = await archiveMcpServerAction(account, server.id, server.version);
        if (isActionRefusal(result)) {
          setRefusal(result);
          return;
        }
        router.refresh();
        handleOpenChange(false);
      } catch (err) {
        setFailure(err instanceof Error ? err.message : 'Unknown error');
      }
    });
  };

  const handleOpenChange = (nextOpen: boolean) => {
    setOpen(nextOpen);
    onOpenChangeAction?.(nextOpen);
  };

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>
            {t('deleteServerTitle', { defaultValue: 'Delete MCP Server' })}
          </DialogTitle>
          <DialogDescription>
            {t('deleteServerDescription', {
              name: server.name,
              defaultValue: `Are you sure you want to delete the MCP server "${server.name}"? Its tools are removed with it. This action cannot be undone.`,
            })}
          </DialogDescription>
        </DialogHeader>

        {refusal && (
          <McpServerDeleteRefusalNotice
            refusal={refusal}
            pending={pending}
            onArchiveInstead={handleArchiveInstead}
          />
        )}

        {failure && (
          <Alert variant="destructive">
            <AlertCircle className="size-4" />
            <AlertDescription>
              <p>{failure}</p>
            </AlertDescription>
          </Alert>
        )}

        <DialogFooter className="mt-4 flex justify-end gap-2">
          <DialogClose asChild>
            <Button type="button" variant="outline">
              {t('cancelButton', { defaultValue: 'Cancel' })}
            </Button>
          </DialogClose>
          <Button
            type="button"
            variant="destructive"
            disabled={pending}
            onClick={handleDelete}
          >
            {pending
              ? t('deleting', { defaultValue: 'Deleting...' })
              : t('deleteButton', { defaultValue: 'Delete' })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/**
 * Why the server was not deleted. A server in use is archived instead: the
 * notice says so and carries the button.
 */
export function McpServerDeleteRefusalNotice({
  refusal,
  pending = false,
  onArchiveInstead,
}: {
  refusal: ActionRefusal;
  pending?: boolean;
  onArchiveInstead?: () => void;
}) {
  const { t } = useTranslation('mcp');

  if (refusal.code === 'in_use') {
    return (
      <Alert variant="destructive" data-testid="mcp-server-in-use">
        <AlertCircle className="size-4" />
        <AlertDescription>
          <p className="mb-2 font-semibold">
            {t('serverInUseError', {
              defaultValue: 'This server is still in use and was not deleted.',
            })}
          </p>
          <p className="text-sm">{refusal.message}</p>
          {onArchiveInstead ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="mt-3"
              disabled={pending}
              onClick={onArchiveInstead}
              data-testid="mcp-archive-instead"
            >
              {t('archiveInstead', { defaultValue: 'Archive it instead' })}
            </Button>
          ) : null}
        </AlertDescription>
      </Alert>
    );
  }
  return (
    <Alert variant="destructive" data-testid="mcp-server-delete-refused">
      <AlertCircle className="size-4" />
      <AlertDescription>
        <p>{refusal.message}</p>
      </AlertDescription>
    </Alert>
  );
}
