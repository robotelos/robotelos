'use client';

import { type ReactNode, useEffect, useRef } from 'react';

import Link from 'next/link';
import { usePathname, useSearchParams } from 'next/navigation';

import { Button } from '~/components/ui/button';

/**
 * Where keyboard focus goes after "Clear filters" (#1860). The link that had
 * it is replaced by the list, so focus would fall to the page's start. The
 * link leaves a request for the page it goes to; that page's list takes it
 * once. A request nothing takes expires, so it cannot pull focus out of a
 * search field later (review H1). It lives in this module, not in storage: a
 * client navigation keeps it, a reload starts clean.
 */
const REQUEST_TTL_MS = 5_000;

export function createListFocusRequests(now: () => number) {
  let pending: { href: string; at: number } | null = null;

  return {
    request(href: string) {
      pending = { href, at: now() };
    },
    /** Whether a fresh request is waiting for `href`; taking it removes it. */
    take(href: string): boolean {
      const request = pending;
      if (!request) return false;
      if (now() - request.at > REQUEST_TTL_MS) {
        pending = null;
        return false;
      }
      if (request.href !== href) return false;
      pending = null;
      return true;
    },
  };
}

const requests = createListFocusRequests(() => Date.now());

/** A plain click navigates here; a modified one opens the page elsewhere. */
export function shouldRequestFocusOnClick(event: {
  button: number;
  metaKey: boolean;
  ctrlKey: boolean;
  shiftKey: boolean;
  altKey: boolean;
}): boolean {
  return (
    event.button === 0 &&
    !event.metaKey &&
    !event.ctrlKey &&
    !event.shiftKey &&
    !event.altKey
  );
}

function hrefOf(pathname: string, search: string) {
  return search ? `${pathname}?${search}` : pathname;
}

/** A link's address as the page it lands on will see it. */
function normalizeHref(href: string) {
  const url = new URL(href, 'http://local');
  return hrefOf(url.pathname, url.searchParams.toString());
}

/**
 * The list, or its empty state, as the place focus lands after a clear. In an
 * empty state that is its heading, which a screen reader reads; otherwise the
 * list itself. `state` is the list's state: when it changes after a clear,
 * the new content takes focus.
 */
export function ListFocusTarget(props: {
  state: string;
  /** Names the place focus lands, so a screen reader says what it is. */
  label?: string;
  children: ReactNode;
}) {
  const ref = useRef<HTMLDivElement | null>(null);
  const pathname = usePathname() ?? '';
  const search = useSearchParams()?.toString() ?? '';

  useEffect(() => {
    if (!requests.take(hrefOf(pathname, search))) return;
    const heading = ref.current?.querySelector<HTMLElement>(
      '[data-list-focus-heading]',
    );
    (heading ?? ref.current)?.focus({ preventScroll: true });
  }, [props.state, pathname, search]);

  return (
    <div
      ref={ref}
      tabIndex={-1}
      role={props.label ? 'region' : undefined}
      aria-label={props.label}
      data-test="list-focus-target"
      className="outline-none"
    >
      {props.children}
    </div>
  );
}

/** "Clear filters" and "Go to the first page", which hand focus to the list. */
export function ListClearLink(props: { href: string; label: string }) {
  return (
    <Button asChild variant="outline" size="sm" className="mt-4">
      <Link
        href={props.href}
        data-test="list-empty-state-clear"
        onClick={(event) => {
          if (shouldRequestFocusOnClick(event)) {
            requests.request(normalizeHref(props.href));
          }
        }}
      >
        {props.label}
      </Link>
    </Button>
  );
}
