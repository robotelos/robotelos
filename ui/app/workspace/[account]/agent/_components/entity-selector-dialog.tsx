// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { Button } from '~/components/ui/button';
import { type ReactNode, useState } from 'react';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '~/components/ui/dialog';
import { Settings2 } from 'lucide-react';
import { cn } from '~/lib/utils';
import { useTranslation } from 'react-i18next';

export interface EntitySelectorDialogProps {
  title: string;
  description?: string;
  triggerLabel?: string;
  selectedCount?: number;
  triggerFullWidth?: boolean;
  triggerClassName?: string;
  children: ReactNode;
}

/** A button that opens a dialog holding a picker; the button shows how many items are selected. */
export function EntitySelectorDialog(props: EntitySelectorDialogProps) {
  const { title, description, triggerLabel, children, triggerClassName } = props;
  const { selectedCount = 0, triggerFullWidth = true } = props;
  const [isOpen, setIsOpen] = useState<boolean>(false);
  const { t: tr } = useTranslation('common');

  return (
    <Dialog onOpenChange={setIsOpen} open={isOpen}>
      <DialogTrigger asChild>
        <Button
          size="sm"
          variant="outline"
          className={cn('justify-between', triggerFullWidth ? 'w-full' : 'w-auto', triggerClassName)}
        >
          <span className="gap-2 flex items-center">
            <Settings2 className="size-4" />
            {triggerLabel || title}
          </span>
          {selectedCount > 0 ? (
            <span className="px-2 py-0.5 text-xs font-medium rounded-full bg-primary/10 text-primary">
              {selectedCount}
            </span>
          ) : null}
        </Button>
      </DialogTrigger>

      <DialogContent className="max-w-4xl max-h-[85vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          {description ? <DialogDescription>{description}</DialogDescription> : null}
        </DialogHeader>

        <div className="py-4">{children}</div>

        <div className="pt-4 gap-2 flex justify-end border-t">
          <Button onClick={() => setIsOpen(false)}>{tr('done', { defaultValue: 'Done' })}</Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}
