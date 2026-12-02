import { Loader2 } from 'lucide-react';

import { Trans } from '~/components/app/trans';
import { cn } from '~/lib/utils';

/** A spinner in the middle of the place where the content will appear, announced as a status. */
export function Loading({ className }: { className?: string }) {
  return (
    <div role="status" className={cn('flex min-h-40 w-full flex-1 items-center justify-center', className)}>
      <Loader2 aria-hidden="true" className="text-muted-foreground size-6 animate-spin" />
      <span className="sr-only">
        <Trans i18nKey="common:loading" defaults="Loading" />
      </span>
    </div>
  );
}

/** What a route shows while it loads (its `loading.tsx`): a line along the top of the window and the spinner. */
export function RouteLoading() {
  return (
    <>
      <div aria-hidden="true" className="bg-primary fixed inset-x-0 top-0 z-50 h-0.5 animate-pulse" />
      <Loading />
    </>
  );
}
