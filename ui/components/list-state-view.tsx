import type { ReactNode } from 'react';

import type { LucideIcon } from 'lucide-react';

import { ListEmptyState } from '~/components/list-empty-state';
import { ListFocusTarget } from '~/components/list-focus';
import type { ListState } from '~/components/list-state';

/**
 * The body of a list page (#1287): the table when there are rows, otherwise
 * the one empty state, in the variant `resolveListState` chose.
 */
export function ListStateView(props: {
  state: ListState;
  empty: {
    icon: LucideIcon;
    title: string;
    description: string;
    action?: ReactNode;
  };
  noMatches: {
    title: string;
    description: string;
    clearLabel: string;
    pastEndTitle: string;
    pastEndDescription: string;
    firstPageLabel: string;
    clearHref: string;
    /** The first page with the filters kept; the list itself when omitted. */
    firstPageHref?: string;
    /** Names the list where focus lands after a clear (#1860). */
    listLabel?: string;
  };
  children: ReactNode;
}) {
  const text = props.noMatches;
  const announcement =
    props.state === 'rows'
      ? ''
      : props.state === 'empty'
        ? props.empty.title
        : props.state === 'past-end'
          ? text.pastEndTitle
          : text.title;

  return (
    <>
      {/* One short sentence, in a region that is there in every state, the
          table's too: a screen reader hears the change (#1860). */}
      <p role="status" className="sr-only" data-test="list-state-announcement">
        {announcement}
      </p>
      <ListFocusTarget state={props.state} label={text.listLabel}>
        <ListStateBody {...props} />
      </ListFocusTarget>
    </>
  );
}

function ListStateBody(props: Parameters<typeof ListStateView>[0]) {
  if (props.state === 'rows') {
    return <>{props.children}</>;
  }

  if (props.state === 'empty') {
    return <ListEmptyState variant="empty" {...props.empty} />;
  }

  const text = props.noMatches;

  if (props.state === 'past-end') {
    return (
      <ListEmptyState
        variant="past-end"
        title={text.pastEndTitle}
        description={text.pastEndDescription}
        clearLabel={text.firstPageLabel}
        clearHref={text.firstPageHref ?? text.clearHref}
      />
    );
  }

  return (
    <ListEmptyState
      variant="no-matches"
      title={text.title}
      description={text.description}
      clearLabel={text.clearLabel}
      clearHref={text.clearHref}
    />
  );
}

/** The workspace-wide wording of the no-matches state. */
export function listNoMatchesText(t: (key: string) => string) {
  return {
    title: t('common:listEmptyState.noMatchesTitle'),
    description: t('common:listEmptyState.noMatchesDescription'),
    clearLabel: t('common:listEmptyState.clearFilters'),
    pastEndTitle: t('common:listEmptyState.pastEndTitle'),
    pastEndDescription: t('common:listEmptyState.pastEndDescription'),
    firstPageLabel: t('common:listEmptyState.firstPage'),
    listLabel: t('common:listEmptyState.results'),
  };
}
