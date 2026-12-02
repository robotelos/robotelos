// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useTranslation as useT } from 'react-i18next';
import { PlusCircle as AddIcon } from 'lucide-react';

import { Button } from '~/components/ui/button';

import { WorkspaceChannelDialog } from './workspace-channel-dialog';

/** Offers the "add channel" dialog to people allowed to create channels. */
export function ChannelsPageToolbar({ canCreate }: { canCreate: boolean }) {
  const { t: label } = useT('channels');

  return canCreate ? (
    <div className="flex gap-2 items-center">
      <WorkspaceChannelDialog mode="create">
        <Button className="gap-2 inline-flex items-center">
          <AddIcon className="size-4" />
          {label('addChannel')}
        </Button>
      </WorkspaceChannelDialog>
    </div>
  ) : null;
}
