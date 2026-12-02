// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useState } from 'react';

import { Link2, Check } from 'lucide-react';

import { useTranslation } from 'react-i18next';

// Button of the component library.
import { Button } from '~/components/ui/button';

type ComparisonActionsProps = {
  /** Address of the comparison that the button puts on the clipboard. */
  shareUrl: string;
  className?: string;
};

/** How long the "copied" confirmation stays before the button is usable again. */
const CONFIRMATION_MS = 2000;

/** Button that copies the link of the open comparison. */
export function ComparisonActions({ shareUrl, className }: ComparisonActionsProps) {
  const { t } = useTranslation('common');
  const [justCopied, setJustCopied] = useState(false);

  const copyLink = async () => {
    try {
      await navigator.clipboard.writeText(shareUrl);
    } catch (error) {
      console.error('Failed to copy link:', error);
      return;
    }

    setJustCopied(true);
    setTimeout(() => setJustCopied(false), CONFIRMATION_MS);
  };

  const Icon = justCopied ? Check : Link2;
  const labelKey = justCopied ? 'versionComparison.linkCopied' : 'versionComparison.copyLink';

  return (
    <div className={className}>
      <Button variant="outline" size="sm" disabled={justCopied} onClick={copyLink}>
        <Icon className="mr-2 h-4 w-4" />
        {t(labelKey)}
      </Button>
    </div>
  );
}
