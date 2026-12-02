'use client';

import { formatDistanceToNow } from 'date-fns';
import { ArrowLeftRight } from 'lucide-react';

import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';

interface VersionMetadata {
  version: number;
  status: string;
  createdAt?: string | null;
  created_at?: string | null;
  updatedAt?: string | null;
  updated_at?: string | null;
  createdBy?: string | null;
}

interface VersionComparisonHeaderProps {
  version1: VersionMetadata;
  version2: VersionMetadata;
  onSwap?: () => void;
  /** What the two sides are called: an agent has releases, the rest have versions. */
  noun?: 'Version' | 'Release';
}

export function VersionComparisonHeader({
  version1,
  version2,
  onSwap,
  noun = 'Version',
}: VersionComparisonHeaderProps) {
  return (
    <div className="bg-muted/50 flex items-center justify-between gap-4 rounded-lg border p-4">
      <div className="flex-1">
        <VersionCard version={version1} label={`${noun} 1`} />
      </div>

      {onSwap && (
        <Button
          variant="outline"
          size="icon"
          onClick={onSwap}
          title={`Swap ${noun.toLowerCase()}s`}
        >
          <ArrowLeftRight className="h-4 w-4" />
        </Button>
      )}

      <div className="flex-1">
        <VersionCard version={version2} label={`${noun} 2`} />
      </div>
    </div>
  );
}

function VersionCard({
  version,
  label,
}: {
  version: VersionMetadata;
  label: string;
}) {
  const timestamp =
    version.createdAt ??
    version.created_at ??
    version.updatedAt ??
    version.updated_at;
  const parsedTimestamp = timestamp ? new Date(timestamp) : null;
  const hasValidTimestamp =
    parsedTimestamp !== null && !Number.isNaN(parsedTimestamp.getTime());

  return (
    <div className="space-y-2">
      <div className="flex items-center gap-2">
        <span className="text-muted-foreground text-sm font-medium">
          {label}
        </span>
        <Badge variant="outline">v{version.version}</Badge>
        <Badge variant={version.status === 'active' ? 'default' : 'secondary'}>
          {version.status}
        </Badge>
      </div>
      <div className="text-muted-foreground text-xs" suppressHydrationWarning>
        {hasValidTimestamp
          ? `Created ${formatDistanceToNow(parsedTimestamp)} ago`
          : 'Created recently'}
      </div>
    </div>
  );
}
