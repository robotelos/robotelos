// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useTransition, useState } from 'react';

// Navigation and translation hooks.
import { useRouter } from 'next/navigation';

import { useTranslation } from 'react-i18next';

// Dialog parts and the action buttons.
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '~/components/ui/dialog';

import { Button } from '~/components/ui/button';

/** Props of the dialog that asks before a copy of an entity is made. */
type ConfirmDuplicateModalProps = {
  entityName: string;
  entityType: string;
  translationNamespace: string;
  onConfirm: () => Promise<void>;
  onOpenChange?: (isOpen: boolean) => void;
};

export function ConfirmDuplicateModal(props: ConfirmDuplicateModalProps) {
  const { entityName, entityType, onConfirm, onOpenChange } = props;
  const { t } = useTranslation(props.translationNamespace);
  const router = useRouter();
  const [isOpen, setIsOpen] = useState(true);
  const [busy, startTransition] = useTransition();

  const changeOpen = (next: boolean) => {
    setIsOpen(next);
    onOpenChange?.(next);
  };

  const duplicate = () =>
    startTransition(async () => {
      try {
        await onConfirm();
        router.refresh();
        setIsOpen(false);
      } catch (error) {
        console.error('Failed to duplicate:', error);
      }
    });

  const title = t(`duplicate${entityType}Title`, {
    defaultValue: `Duplicate ${entityType}`,
  });
  const description = t(`duplicate${entityType}Description`, {
    defaultValue: `Are you sure you want to duplicate "${entityName}"? A copy will be created with an incremented number.`,
    name: entityName,
  });
  const confirmLabel = busy
    ? t('duplicating', { defaultValue: 'Duplicating...' })
    : t(`duplicate${entityType}Button`, { defaultValue: 'Duplicate' });

  return (
    <Dialog open={isOpen} onOpenChange={changeOpen}>
      <DialogContent className="w-full max-w-md">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>

        <DialogFooter className="mt-4 flex justify-end gap-2">
          <DialogClose asChild>
            <Button type="button" variant="outline" onClick={() => setIsOpen(false)}>
              {t('cancelButton', { defaultValue: 'Cancel' })}
            </Button>
          </DialogClose>

          <Button type="button" disabled={busy} onClick={duplicate}>
            {confirmLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
