// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useTransition, useState } from 'react';

// Error toasts for a failed delete.
import { toast } from 'sonner';

import { useTranslation } from 'react-i18next';

// Dialog parts and the buttons of the footer.
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '~/components/ui/dialog';

import { Button } from '~/components/ui/button';

/**
 * Thrown by an `onDelete` that was refused only because other things still
 * depend on the item, which a forced delete would remove as well. The dialog
 * then lists `items`, shows `consequence` and offers "Delete anyway"; that
 * button calls `onDelete` again with `{ force: true }`.
 *
 * It is an error so that every other `onDelete` keeps working unchanged. Build
 * it on the client from a server action's typed result: an error thrown on the
 * server loses its message in production.
 */
export class DeleteNeedsConfirmationError extends Error {
  constructor(
    message: string,
    readonly items: readonly string[],
    readonly consequence: string,
  ) {
    super(message);
    this.name = 'DeleteNeedsConfirmationError';
  }
}

type Deletable = { id: string | null; name: string };

export type ConfirmDeleteModalProps<T extends Deletable> = {
  entity: T;
  /** Display name of the kind of item, for example "Skill"; used in default keys and texts. */
  entityType?: string;
  translationNamespace: string;
  onDelete: (id: string, options?: { force?: boolean }) => Promise<void>;
  onOpenChangeAction?: (open: boolean) => void;
  titleKey?: string;
  descriptionKey?: string;
  className?: string;
};

export function ConfirmDeleteModal<T extends Deletable>(props: ConfirmDeleteModalProps<T>) {
  const { entity, entityType = 'Item', onDelete, onOpenChangeAction } = props;
  const { t } = useTranslation(props.translationNamespace);

  const [isOpen, setIsOpen] = useState(true);
  const [isPending, startTransition] = useTransition();
  const [refusal, setRefusal] = useState<DeleteNeedsConfirmationError | null>(null);

  const changeOpen = (next: boolean) => {
    setIsOpen(next);
    onOpenChangeAction?.(next);
  };

  const remove = () =>
    startTransition(async () => {
      try {
        if (entity?.id) {
          await onDelete(entity.id, refusal ? { force: true } : undefined);
        }
        setIsOpen(false);
      } catch (error) {
        if (error instanceof DeleteNeedsConfirmationError) {
          setRefusal(error);
          return;
        }
        toast.error(
          error instanceof Error
            ? error.message
            : t('deleteFailed', { defaultValue: 'Failed to delete item' }),
        );
      }
    });

  const titleText = t(props.titleKey || `delete${entityType}Title`, {
    defaultValue: `Delete ${entityType}`,
  });
  const descriptionText = t(props.descriptionKey || `delete${entityType}Description`, {
    name: entity.name,
    defaultValue: `Are you sure you want to delete the ${entityType.toLowerCase()} "{{name}}"? This action cannot be undone.`,
  });

  let confirmLabel = t('deleteButton', { defaultValue: 'Delete' });
  if (refusal) confirmLabel = t('deleteAnywayButton', { defaultValue: 'Delete anyway' });
  if (isPending) confirmLabel = t('deleting', { defaultValue: 'Deleting...' });

  return (
    <Dialog open={isOpen} onOpenChange={changeOpen}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>{titleText}</DialogTitle>
          <DialogDescription>{descriptionText}</DialogDescription>
        </DialogHeader>

        {refusal && (
          <div
            role="alert"
            data-test="delete-needs-confirmation"
            className="border-destructive/40 bg-destructive/5 space-y-2 rounded-md border p-3 text-sm"
          >
            <p className="text-foreground font-medium">{refusal.message}</p>
            {refusal.items.length > 0 && (
              <ul className="list-disc space-y-1 pl-5">
                {refusal.items.map((item) => (
                  <li key={item}>{item}</li>
                ))}
              </ul>
            )}
            <p className="text-muted-foreground">{refusal.consequence}</p>
          </div>
        )}

        <DialogFooter className="mt-4 flex justify-end gap-2">
          <DialogClose asChild>
            <Button type="button" variant="outline" onClick={() => changeOpen(false)}>
              {t('cancelButton', { defaultValue: 'Cancel' })}
            </Button>
          </DialogClose>

          <Button
            type="button"
            variant="destructive"
            disabled={isPending}
            data-test={refusal ? 'confirm-delete-anyway' : 'confirm-delete-submit'}
            onClick={remove}
          >
            {confirmLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
