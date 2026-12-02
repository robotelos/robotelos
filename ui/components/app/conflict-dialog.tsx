// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { Users, AlertTriangle, Clock, RefreshCw } from 'lucide-react';

// Building blocks from the component library.
import { AlertDescription, Alert } from '~/components/ui/alert';

import { Badge } from '~/components/ui/badge';

import { Button } from '~/components/ui/button';

import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '~/components/ui/dialog';

// Helpers.
import { formatUtcTimestamp } from '~/lib/format-timestamp';

import { cn } from '~/lib/utils';

type StoredVersion = {
  version: number;
  updated_at: string;
  updated_by: string;
  updatedByName: string;
};

type ConflictDialogProps = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  conflictData: {
    currentData: StoredVersion;
    attemptedVersion: number;
    message: string;
  };
  onForceSave: () => void;
  onCancel: () => void;
  onRefresh: () => void;
  isPending?: boolean;
};

const OPTIONS = [
  { dot: 'bg-primary', label: 'Force Save:' },
  { dot: 'bg-gray-500', label: 'Cancel:' },
  { dot: 'bg-green-500', label: 'Refresh & Review:' },
] as const;

export function ConflictDialog(props: ConflictDialogProps) {
  const { open, onOpenChange, onForceSave, onCancel, onRefresh, isPending = false } = props;
  const { currentData: stored, attemptedVersion, message } = props.conflictData;

  const optionText = [
    `Overwrite the current version and create v${stored.version + 1}`,
    'Discard your changes and return to the form',
    'Reload the page to see the latest changes',
  ];

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="w-full max-w-md">
        <DialogHeader>
          <DialogTitle className="flex gap-2 items-center">
            <AlertTriangle className="h-5 w-5 text-orange-500" />
            Version Conflict Detected
          </DialogTitle>
          <DialogDescription>Someone else modified this entity while you were editing.</DialogDescription>
        </DialogHeader>

        <div className="space-y-4">
          <Alert>
            <AlertTriangle className="size-4" />
            <AlertDescription>{message}</AlertDescription>
          </Alert>

          <div className="space-y-3">
            <h4 className="text-sm font-medium">Version Details:</h4>

            <div className="grid gap-3">
              <div className="bg-muted/50 flex items-center justify-between rounded-lg border p-3">
                <div className="space-y-1">
                  <div className="flex gap-2 items-center">
                    <Badge variant="default">Current Version</Badge>
                    <span className="text-sm font-medium">v{stored.version}</span>
                  </div>
                  <div className="text-muted-foreground flex gap-2 items-center text-xs">
                    <Users className="h-3 w-3" />
                    <span>{stored.updatedByName}</span>
                    <Clock className="ml-2 h-3 w-3" />
                    <span>{formatUtcTimestamp(stored.updated_at)}</span>
                  </div>
                </div>
              </div>

              <div className="flex items-center justify-between rounded-lg border bg-orange-50 p-3 dark:bg-orange-950/20">
                <div className="space-y-1">
                  <div className="flex gap-2 items-center">
                    <Badge variant="outline">Your Version</Badge>
                    <span className="text-sm font-medium">v{attemptedVersion}</span>
                  </div>
                  <div className="text-xs text-muted-foreground">
                    Based on the version you started editing
                  </div>
                </div>
              </div>
            </div>
          </div>

          <div className="space-y-2">
            <h4 className="text-sm font-medium">What would you like to do?</h4>

            <div className="text-muted-foreground space-y-2 text-sm">
              {OPTIONS.map((option, index) => (
                <div key={option.label} className="flex items-start gap-2">
                  <div className={cn('mt-2 h-1.5 w-1.5 shrink-0 rounded-full', option.dot)} />
                  <div>
                    <strong>{option.label}</strong> {optionText[index]}
                  </div>
                </div>
              ))}
            </div>
          </div>
        </div>

        <DialogFooter className="flex-col gap-2 sm:flex-row">
          <Button variant="outline" className="w-full sm:w-auto" disabled={isPending} onClick={onCancel}>
            Cancel
          </Button>
          <Button variant="outline" className="w-full sm:w-auto" disabled={isPending} onClick={onRefresh}>
            <RefreshCw className="mr-2 size-4" />
            Refresh
          </Button>
          <Button
            className="w-full bg-orange-500 text-white hover:bg-orange-600 sm:w-auto"
            disabled={isPending}
            onClick={onForceSave}
          >
            <AlertTriangle className="mr-2 size-4" />
            {isPending ? 'Saving...' : 'Force Save'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
