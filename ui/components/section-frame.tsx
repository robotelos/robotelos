'use client';

import {
  type ReactNode,
  createContext,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';

import Link, { useLinkStatus } from 'next/link';
import { usePathname, useSearchParams } from 'next/navigation';

import { Loader2, Search } from 'lucide-react';

import { cn } from '~/lib/utils';

import { resolveActiveHref } from './resolve-active-href';
import { filterSections } from './section-frame-filter';
import { SECTION_ICONS, type SectionIconName } from './section-icons';

export { resolveActiveHref };

export interface SectionFrameItem {
  id: string;
  label: string;
  href: string;
  /**
   * Every item has one: beside its label it tells an item you can open from
   * the quiet name of its group (#1806).
   */
  icon: SectionIconName;
}

export interface SectionFrameSection {
  id: string;
  /** No description below it: the items say what the group is for (#1806). */
  label: string;
  items: SectionFrameItem[];
}

/**
 * A menu item's text, with a spinner while its page loads: no loading boundary
 * sits below an area's frame, so the current page stays on screen until the
 * next one is ready, and a slow one would otherwise look like a dead click.
 */
function SectionFrameLinkLabel(props: { label: string }) {
  const { pending } = useLinkStatus();

  return (
    <span
      className="inline-flex items-center gap-2"
      data-pending={pending ? 'true' : undefined}
      aria-busy={pending ? 'true' : undefined}
    >
      {props.label}
      {pending ? (
        <Loader2 className="h-3 w-3 animate-spin" aria-hidden="true" />
      ) : null}
    </span>
  );
}

/**
 * One area with a grouped side menu and its pages beside it (#1284): the
 * workspace's Settings, and the shared libraries under Resources (#1283).
 * On a narrow screen the menu sits above the page and scrolls sideways.
 */
const SCROLL_ROOM = 16;

/**
 * Where the sideways menu should scroll to show an item, or null when it is
 * already in view. Positions are relative to the menu's own left edge.
 */
export function sidewaysScrollFor(
  menu: { scrollLeft: number; clientWidth: number },
  item: { left: number; width: number },
): number | null {
  const visibleFrom = menu.scrollLeft;
  const visibleTo = menu.scrollLeft + menu.clientWidth;
  if (item.left >= visibleFrom && item.left + item.width <= visibleTo) {
    return null;
  }
  return item.left < visibleFrom
    ? Math.max(0, item.left - SCROLL_ROOM)
    : Math.max(0, item.left + item.width - menu.clientWidth + SCROLL_ROOM);
}

/**
 * Entries whose page holds unsaved changes (#1880): each carries a dot, like
 * an editor's unsaved tab, named for a screen reader by `label`. The page's
 * own client state knows which; the menu is drawn from the server, so the
 * marks reach it through this context.
 */
interface SectionFrameMarks {
  marked: ReadonlySet<string>;
  label: string;
}

const SectionFrameMarksContext = createContext<SectionFrameMarks | null>(null);

export function SectionFrameMarksProvider(props: {
  marked: readonly string[];
  label: string;
  children: ReactNode;
}) {
  const key = props.marked.join('|');
  const value = useMemo(
    () => ({ marked: new Set(props.marked), label: props.label }),
    // `marked` is a new array on every render; its content is what counts.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [key, props.label],
  );

  return (
    <SectionFrameMarksContext.Provider value={value}>
      {props.children}
    </SectionFrameMarksContext.Provider>
  );
}

function SectionFrameItemMark(props: { label: string }) {
  return (
    <span
      data-test="section-frame-item-mark"
      className="ml-auto flex shrink-0 items-center"
    >
      <span
        aria-hidden="true"
        className="bg-primary h-1.5 w-1.5 rounded-full"
      />
      <span className="sr-only">{props.label}</span>
    </span>
  );
}

export interface SectionFrameSearchLabels {
  /** What the search field is for, for a screen reader and as its placeholder. */
  label: string;
  /** Said in the menu's place when nothing matches. */
  noMatches: string;
}

export function SectionFrame(props: {
  title: string;
  sections: SectionFrameSection[];
  search: SectionFrameSearchLabels;
  /**
   * Search parameters every item keeps from the current URL — an agent's
   * selected version (#1286). Everything else in the URL belongs to one page.
   */
  keepSearchParams?: readonly string[];
  children: ReactNode;
}) {
  const pathname = usePathname() ?? '';
  // What was typed is for finding a page, on the page it was typed on: once
  // another one is open, the whole menu is back.
  const [typed, setTyped] = useState({ query: '', pathname });
  const query = typed.pathname === pathname ? typed.query : '';
  const setQuery = (next: string) => setTyped({ query: next, pathname });

  // The field is only there from `lg` up; below it, nothing may stay
  // filtered with no field left to clear it.
  useEffect(() => {
    const wide = window.matchMedia?.('(min-width: 1024px)');
    if (!wide) return;
    const clearWhenNarrow = () => {
      if (!wide.matches) setTyped((current) => ({ ...current, query: '' }));
    };
    wide.addEventListener('change', clearWhenNarrow);
    return () => wide.removeEventListener('change', clearWhenNarrow);
  }, []);

  return (
    <div
      data-test="section-frame"
      className="flex min-w-0 flex-1 flex-col gap-6 lg:flex-row lg:gap-8"
    >
      <SectionFrameMenu
        title={props.title}
        sections={props.sections}
        search={props.search}
        keepSearchParams={props.keepSearchParams}
        query={query}
        onQueryChange={setQuery}
      />

      <div className="flex min-w-0 flex-1 flex-col">{props.children}</div>
    </div>
  );
}

/**
 * The menu itself, narrowed to `query` (#1806): the items whose names hold
 * what was typed, or every item of a group whose name does. The frame keeps
 * what was typed; this draws it.
 */
export function SectionFrameMenu(props: {
  title: string;
  sections: SectionFrameSection[];
  search: SectionFrameSearchLabels;
  keepSearchParams?: readonly string[];
  query: string;
  onQueryChange: (query: string) => void;
}) {
  const pathname = usePathname() ?? '';
  const marks = useContext(SectionFrameMarksContext);
  // The page you are on is found among all items, not only the matches, so it
  // stays marked while you search.
  const active = resolveActiveHref(
    pathname,
    props.sections.flatMap((section) => section.items.map((item) => item.href)),
  );
  const shown = filterSections(props.sections, props.query);
  const activeLink = useRef<HTMLAnchorElement>(null);
  const searchParams = useSearchParams();
  const kept = new URLSearchParams();
  for (const name of props.keepSearchParams ?? []) {
    const value = searchParams?.get(name);
    if (value !== null && value !== undefined) kept.set(name, value);
  }
  const keptQuery = kept.toString();
  const scroller = useRef<HTMLDivElement>(null);

  // On a narrow screen the menu scrolls sideways; keep the current page's
  // item in view instead of wherever the scroll was left. Sideways only, on
  // the menu itself: `scrollIntoView` also scrolled the page back up to the
  // menu, undoing the browser's own scroll restore on back and forward.
  useEffect(() => {
    const menu = scroller.current;
    const link = activeLink.current;
    if (!menu || !link) return;
    const left = sidewaysScrollFor(menu, {
      left: link.offsetLeft - menu.offsetLeft,
      width: link.offsetWidth,
    });
    if (left !== null) menu.scrollTo?.({ left });
  }, [active]);

  return (
    <nav
      aria-label={props.title}
      className="lg:sticky lg:top-4 lg:w-56 lg:shrink-0 lg:self-start lg:pl-4"
    >
      <div className="relative mb-3 hidden lg:mt-5 lg:block">
        <Search
          aria-hidden="true"
          className="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2"
        />
        <input
          type="search"
          data-test="section-frame-search"
          aria-label={props.search.label}
          placeholder={props.search.label}
          value={props.query}
          onChange={(event) => props.onQueryChange(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Escape') props.onQueryChange('');
          }}
          className={cn(
            'border-input bg-background h-8 w-full rounded-md border py-1 pr-2 pl-8 text-sm',
            'placeholder:text-muted-foreground',
            'focus-visible:ring-ring focus-visible:ring-2 focus-visible:outline-none',
          )}
        />
      </div>

      <div
        ref={scroller}
        className="flex gap-6 overflow-x-auto pb-2 lg:flex-col lg:gap-4 lg:overflow-visible lg:pb-0"
      >
        {/* Always there, so a screen reader hears it when it fills. */}
        <p
          role="status"
          data-test="section-frame-no-matches"
          className="text-muted-foreground px-2 text-sm empty:hidden"
        >
          {shown.length === 0 ? props.search.noMatches : null}
        </p>
        {shown.map((section) => (
          <div key={section.id} className="flex shrink-0 flex-col gap-0.5">
            {/* A label, not a heading: the page's own h1 comes first. Quiet
                and small, so it reads as the name of a group, not an item. */}
            <p
              id={`section-frame-group-${section.id}`}
              className="text-muted-foreground px-2 pb-1 text-[11px] font-medium tracking-wider uppercase"
            >
              {section.label}
            </p>
            <ul
              aria-labelledby={`section-frame-group-${section.id}`}
              className="flex gap-0.5 lg:flex-col"
            >
              {section.items.map((item) => {
                const isActive = item.href === active;
                const Icon = SECTION_ICONS[item.icon] ?? null;

                return (
                  <li key={item.id}>
                    <Link
                      ref={isActive ? activeLink : undefined}
                      href={keptQuery ? `${item.href}?${keptQuery}` : item.href}
                      data-test={`section-frame-item-${item.id}`}
                      aria-current={isActive ? 'page' : undefined}
                      className={cn(
                        'flex items-center gap-2 rounded-md px-2 py-1.5 text-sm whitespace-nowrap transition-colors',
                        'focus-visible:ring-ring focus-visible:ring-2 focus-visible:outline-none',
                        isActive
                          ? 'bg-muted text-foreground font-medium'
                          : 'text-foreground/85 hover:bg-muted/60 hover:text-foreground',
                      )}
                    >
                      {Icon ? (
                        <Icon
                          aria-hidden="true"
                          className={cn(
                            'h-4 w-4 shrink-0',
                            isActive ? 'text-foreground' : 'opacity-70',
                          )}
                        />
                      ) : null}
                      <SectionFrameLinkLabel label={item.label} />
                      {marks?.marked.has(item.id) ? (
                        <SectionFrameItemMark label={marks.label} />
                      ) : null}
                    </Link>
                  </li>
                );
              })}
            </ul>
          </div>
        ))}
      </div>
    </nav>
  );
}
