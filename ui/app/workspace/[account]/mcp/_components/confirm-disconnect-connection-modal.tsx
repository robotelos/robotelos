'use client';

import { isActionRefusal } from '~/lib/action-refusal';
import { useTransition } from 'react';
import { Button } from '~/components/ui/button';
import { useRouter } from 'next/navigation';
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '~/components/ui/dialog';
import { useTranslation } from 'react-i18next';
import { reportDeploymentMismatch } from '~/lib/deployment-mismatch';
import { toast } from 'sonner';
import { archiveMcpServerAction } from '../_lib/server/mcp-server-actions';

/**
 * Disconnect retires the server (the API calls it archive): it is hidden and
 * not called, and the skills that allow its tools keep their versions. It
 * can be connected again from the Disconnected filter.
 */
export function ConfirmDisconnectConnectionModal({
  account,
  connection,
  onOpenChangeAction,
}: {
  account: string;
  connection: { id: string; name: string; version: number };
  onOpenChangeAction: (open: boolean) => void;
}) {
  const { t } = useTranslation('mcp');
  const router = useRouter();
  const [pending, startTransition] = useTransition();

  const handleDisconnect = () => {
    startTransition(async () => {
      try {
        const result = await archiveMcpServerAction(account, connection.id, connection.version);
        // A refusal comes back as data (a thrown message is masked in production builds).
        if (isActionRefusal(result)) {
          toast.error(result.message);
          return;
        }
        toast.success(
          t('serverDisconnected', {
            defaultValue: 'MCP server disconnected',
          }),
        );
        router.refresh();
        onOpenChangeAction(false);
      } catch (error) {
        // A redeploy mid-session shows the reload notice, not Next.js's sentence.
        if (reportDeploymentMismatch(error)) return;
        toast.error(
          error instanceof Error
            ? error.message
            : t('disconnectError', {
                defaultValue: 'Failed to disconnect MCP server',
              }),
        );
      }
    });
  };

  return (
    <Dialog open onOpenChange={onOpenChangeAction}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>
            {t('disconnectConnectionTitle', {
              defaultValue: 'Disconnect MCP server',
            })}
          </DialogTitle>
          <DialogDescription>
            {t('disconnectConnectionDescription', {
              name: connection.name,
              defaultValue: `"${connection.name}" is hidden and no longer called. Its tools, and the skills that allow them, stay as they are; it can be connected again later.`,
            })}
          </DialogDescription>
        </DialogHeader>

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
            onClick={handleDisconnect}
            data-testid="mcp-confirm-disconnect"
          >
            {t('disconnect', { defaultValue: 'Disconnect' })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
