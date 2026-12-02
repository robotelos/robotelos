// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useState, useCallback } from 'react';

import { useRouter } from 'next/navigation';

// Translation of the toast texts.
import { useTranslation } from 'react-i18next';

import { toast } from 'sonner';

// How an action's result becomes a message for the person.
import { feedbackFromResult } from '~/lib/action-feedback';

import { toastCaughtError, toastActionFeedback } from '~/lib/action-feedback-toast';

import { isActionRefusal } from '~/lib/action-refusal';

import { type ConflictData, conflictOf } from './optimistic-locking-conflict';

type UseOptimisticLockingProps<T> = {
  /** Saves the data; `forceSave` is true when the person chose to overwrite. */
  onSave: (data: T, forceSave?: boolean) => Promise<unknown>;
  onSuccess?: (result: unknown) => void;
  onError?: (error: Error) => void;
  onSuccessMessage?: string;
  entityName?: string;
};

/**
 * Save handler for forms whose record carries a version. When the save comes
 * back as a conflict, it keeps the payload so the person can overwrite
 * (`handleForceSave`), discard (`handleCancel`) or reload (`handleRefresh`).
 */
export function useOptimisticLocking<T>({
  onSave,
  onSuccess,
  onError,
  onSuccessMessage = 'Saved successfully',
  entityName = 'item',
}: UseOptimisticLockingProps<T>) {
  const router = useRouter();
  const { t } = useTranslation('common');

  const [isPending, setIsPending] = useState(false);
  const [conflict, setConflict] = useState<ConflictData | null>(null);
  const [showConflictDialog, setShowConflictDialog] = useState(false);
  const [heldPayload, setHeldPayload] = useState<T | null>(null);

  const closeConflict = useCallback(() => {
    setShowConflictDialog(false);
    setConflict(null);
    setHeldPayload(null);
  }, []);

  const handleSave = useCallback(
    async (data: T, forceSave: boolean = false) => {
      setIsPending(true);
      closeConflict();

      try {
        const result = await onSave(data, forceSave);

        const found = conflictOf(result);
        if (found) {
          setConflict(found);
          setHeldPayload(data);
          setShowConflictDialog(true);
          return;
        }

        // A refusal the action returned (for instance "this model is not
        // available in this workspace") is neither a success nor a fault.
        // Its message is written for the person, so it becomes the toast.
        if (isActionRefusal(result)) {
          const feedback = feedbackFromResult(result);
          if (feedback) toastActionFeedback(feedback, t);
          onError?.(new Error(result.message));
          return;
        }

        toast.success(onSuccessMessage);
        onSuccess?.(result);
        return result;
      } catch (error) {
        console.error(`Failed to save ${entityName}:`, error);
        // A server fault is shown by its reference, never by its masked
        // message; an error thrown on the client keeps its own text.
        toastCaughtError(error, t, `Failed to save ${entityName}`);
        onError?.(error instanceof Error ? error : new Error(`Failed to save ${entityName}`));
        throw error;
      } finally {
        setIsPending(false);
      }
    },
    [onSave, onSuccess, onError, onSuccessMessage, entityName, t, closeConflict],
  );

  const handleForceSave = useCallback(async () => {
    if (!conflict || heldPayload === null) return;

    setShowConflictDialog(false);
    await handleSave(heldPayload, true);
  }, [conflict, heldPayload, handleSave]);

  const handleRefresh = useCallback(() => {
    closeConflict();
    router.refresh();
  }, [closeConflict, router]);

  return {
    handleSave,
    isPending,
    conflict,
    showConflictDialog,
    setShowConflictDialog,
    handleForceSave,
    handleCancel: closeConflict,
    handleRefresh,
  };
}
