import type { ReactNode } from 'react';

import { FilterX, type LucideIcon, Undo2 } from 'lucide-react';

import {
  EmptyMedia,
  EmptyState,
  EmptyStateHeading,
  EmptyStateText,
} from '~/components/app/empty-state';

import { ListClearLink } from '~/components/list-focus';

type ListEmptyStateProps =
  | {
      /** Nothing exists yet. */
      variant: 'empty';
      icon: LucideIcon;
      title: string;
      /** One sentence: what will appear here. */
      description: string;
      /**
       * The way to create the first one. Pass the page's own create button,
       * which already hides itself from people who may not create.
       */
      action?: ReactNode;
    }
  | {
      /**
       * Things exist, but not in this view: the filters match none of them
       * (`no-matches`), or the page is past the last one (`past-end`).
       */
      variant: 'no-matches' | 'past-end';
      title: string;
      description: string;
      clearLabel: string;
      /** The list without its filters, on its first page. */
      clearHref: string;
    };

/**
 * The one empty state of a list page (#1287), shown instead of the table.
 * Which variant applies is `resolveListState`'s decision.
 */
export function ListEmptyState(props: ListEmptyStateProps) {
  const Icon =
    props.variant === 'empty'
      ? props.icon
      : props.variant === 'past-end'
        ? Undo2
        : FilterX;

  return (
    // Not a live region itself: `ListStateView` announces one sentence, so a
    // screen reader is not read a heading and a link as one message (#1860).
    <EmptyState
      data-test="list-empty-state"
      data-variant={props.variant}
      className="min-h-64 px-6 py-12"
    >
      <EmptyMedia variant="icon">
        <Icon aria-hidden="true" />
      </EmptyMedia>

      {/* Where focus lands after a clear (#1860): a screen reader reads it. */}
      <EmptyStateHeading
        tabIndex={-1}
        data-list-focus-heading=""
        className="outline-none"
      >
        {props.title}
      </EmptyStateHeading>

      <EmptyStateText className="max-w-md">{props.description}</EmptyStateText>

      {props.variant === 'empty' && props.action ? (
        <div className="mt-4">{props.action}</div>
      ) : null}

      {props.variant !== 'empty' ? (
        <ListClearLink href={props.clearHref} label={props.clearLabel} />
      ) : null}
    </EmptyState>
  );
}
