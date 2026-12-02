'use client';

import { Children, Fragment, type ReactNode } from 'react';

import Link from 'next/link';

import { Check, ChevronDown, ChevronRight } from 'lucide-react';

import { Button } from '~/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '~/components/ui/dropdown-menu';

import { usePathRoot } from './path-root';

/**
 * The line above a page's title saying where you are (#1800): the workspace,
 * then the places above the page, then the page. One bar for every page, the
 * agent's header (#1286) included, so they look and behave the same.
 *
 * A composite: the bar puts a separator between whatever parts it is given —
 * {@link PathLink}, {@link PathText}, {@link PathCurrent} or {@link PathSwitcher} — and starts
 * with the workspace from {@link usePathRoot}.
 */
export function PathBar(props: {
  label: string;
  testId?: string;
  children: ReactNode;
}) {
  const root = usePathRoot();
  const parts = [
    ...(root
      ? [
          <div key="path-root" className="max-w-56 min-w-0">
            {root}
          </div>,
        ]
      : []),
    ...Children.toArray(props.children),
  ];

  return (
    <nav
      aria-label={props.label}
      data-test={props.testId ?? 'path-bar'}
      className="text-muted-foreground flex min-w-0 flex-wrap items-center gap-1 text-sm"
    >
      {parts.map((part, index) => (
        <Fragment key={index}>
          {index > 0 ? <PathSeparator /> : null}
          {part}
        </Fragment>
      ))}
    </nav>
  );
}

function PathSeparator() {
  return (
    <ChevronRight
      aria-hidden
      data-test="path-bar-separator"
      className="text-muted-foreground h-3.5 w-3.5 shrink-0"
    />
  );
}

/** A place above the page. */
export function PathLink(props: {
  href: string;
  testId?: string;
  children: ReactNode;
}) {
  return (
    <Link
      href={props.href}
      data-test={props.testId}
      className="hover:text-foreground rounded-sm px-1 py-0.5 transition-colors"
    >
      {props.children}
    </Link>
  );
}

/** A name that may be cut short keeps its whole text as a tooltip. */
function titleOf(children: ReactNode): string | undefined {
  return typeof children === 'string' ? children : undefined;
}

/** A place above the page shown without a link. */
export function PathText(props: { testId?: string; children: ReactNode }) {
  return (
    <span
      data-test={props.testId}
      title={titleOf(props.children)}
      className="max-w-80 min-w-0 truncate px-1"
    >
      {props.children}
    </span>
  );
}

/** The page you are on. */
export function PathCurrent(props: { testId?: string; children: ReactNode }) {
  return (
    <span
      aria-current="page"
      data-test={props.testId}
      title={titleOf(props.children)}
      className="text-foreground max-w-80 min-w-0 truncate px-1 font-medium"
    >
      {props.children}
    </span>
  );
}

export interface PathSwitcherOption {
  id: string;
  label: ReactNode;
  href: string;
  /** The one you are on: marked, and not a link, because choosing it changes nothing. */
  current?: boolean;
  /** Said after the label, quieter: "latest". */
  note?: ReactNode;
  /** `data-*` attributes the end-to-end tests find an option by. */
  data?: Record<`data-${string}`, string | number>;
}

/**
 * A part that switches in place: the agent you are on, its version. Choosing
 * another one goes to its page; the menu can end in a link to all of them.
 */
export function PathSwitcher(props: {
  /** What the part shows. */
  trigger: ReactNode;
  /** What a screen reader says the part does, with what it is on. */
  ariaLabel: string;
  testId?: string;
  triggerData?: Record<`data-${string}`, string | number>;
  optionTestId?: string;
  options: readonly PathSwitcherOption[];
  all?: { label: string; href: string };
  menuClassName?: string;
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="sm"
          data-test={props.testId}
          {...props.triggerData}
          aria-label={props.ariaLabel}
          className="text-foreground h-7 max-w-64 min-w-0 gap-1 px-2 font-medium"
        >
          {props.trigger}
          <ChevronDown aria-hidden className="h-3.5 w-3.5 shrink-0" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="start"
        className={props.menuClassName ?? 'max-h-80 w-64 overflow-y-auto'}
      >
        {props.options.map((option) =>
          option.current ? (
            <DropdownMenuItem
              key={option.id}
              data-test={props.optionTestId}
              {...option.data}
              aria-current="page"
              className="flex items-center gap-2"
            >
              <Check aria-hidden className="h-3.5 w-3.5 shrink-0" />
              <PathSwitcherOptionText option={option} />
            </DropdownMenuItem>
          ) : (
            <DropdownMenuItem key={option.id} asChild>
              <Link
                href={option.href}
                data-test={props.optionTestId}
                {...option.data}
                className="flex items-center gap-2"
              >
                <span aria-hidden className="h-3.5 w-3.5 shrink-0" />
                <PathSwitcherOptionText option={option} />
              </Link>
            </DropdownMenuItem>
          ),
        )}
        {props.all ? (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem asChild>
              <Link href={props.all.href}>{props.all.label}</Link>
            </DropdownMenuItem>
          </>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function PathSwitcherOptionText(props: { option: PathSwitcherOption }) {
  return (
    <>
      <span className="truncate">{props.option.label}</span>
      {props.option.note ? (
        <span className="text-muted-foreground text-xs">
          {props.option.note}
        </span>
      ) : null}
    </>
  );
}
