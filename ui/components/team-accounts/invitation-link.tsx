'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  Copy,
} from 'lucide-react';
import {
  useTranslation,
} from 'react-i18next';

import {
  Button,
} from '~/components/ui/button';
import {
  Input,
} from '~/components/ui/input';
import {
  toast,
} from 'sonner';

/**
 * One invitation link, to copy. The Control API returns the one-time token
 * of a new invitation to the inviter and sends no mail, so the link is shown where the invitation was made and copied from
 * there. It is not stored: a later page load has only the hash.
 */
export function InvitationLink(props: { email: string; link: string }) {
  const { t } = useTranslation('teams');
  return (
    <div className="flex flex-col space-y-1.5" data-test="invitation-link">
      <span className="text-sm font-medium">{props.email}</span>
      <div className="flex items-center gap-x-2">
        <Input readOnly value={props.link} aria-label={t('invitationLinkFor', { email: props.email })} onFocus={(e) => e.currentTarget.select()} />
        <Button
          type="button"
          variant="outline"
          size="icon"
          data-test="copy-invitation-link"
          aria-label={t('copyInvitationLink')}
          onClick={async () => {
            try {
              await navigator.clipboard.writeText(props.link);
              toast.success(t('inviteLinkCopied'));
            } catch {
              toast.error(t('inviteLinkCopyError'));
            }
          }}
        >
          <Copy className="h-4 w-4" />
        </Button>
      </div>
    </div>
  );
}
