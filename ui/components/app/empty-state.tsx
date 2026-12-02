import { cn } from '~/lib/utils';

/**
 * The frame of "nothing to show here": a dashed box that centres what it is given, top to bottom.
 * The parts below are optional and are shown in the order they are written; anything else (a button,
 * a link) can stand between or after them.
 */
export function EmptyState({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      className={cn('flex w-full flex-1 flex-col items-center justify-center gap-2 rounded-lg border border-dashed text-center', className)}
      {...props}
    />
  );
}

/** The picture above the title. `icon` puts an icon on a small tile; `default` leaves the content as it is. */
export function EmptyMedia({ variant = 'default', className, ...props }: React.ComponentProps<'div'> & { variant?: 'default' | 'icon' }) {
  return (
    <div
      className={cn(
        'mb-2 flex shrink-0 items-center justify-center',
        variant === 'icon' && 'bg-muted text-foreground size-10 rounded-lg [&>svg]:size-6',
        className,
      )}
      {...props}
    />
  );
}

export function EmptyStateHeading({ className, ...props }: React.ComponentProps<'h3'>) {
  return <h3 className={cn('text-lg font-semibold tracking-tight', className)} {...props} />;
}

export function EmptyStateText({ className, ...props }: React.ComponentProps<'p'>) {
  return <p className={cn('text-muted-foreground text-sm', className)} {...props} />;
}
