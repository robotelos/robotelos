// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { Children, type ReactElement, type ReactNode, isValidElement } from 'react';

import { cn } from '~/lib/utils';

import { PageTopBarPath } from './page-top-bar';
import { PageHeaderSidebarTrigger } from './page-header-sidebar-trigger';

// The frame of a screen and the two parts every page is made of.
//
// Frame: <Page> takes the navigation (<PageNavigation>, the sidebar), the bar of a phone (<PageMobileNavigation>) and the
// content, in any order, and lays them out: the navigation beside the page, the phone's bar above the content and only
// where the sidebar is not shown (below `md`, the width at which components/ui/sidebar.tsx shows it), the content in the
// main landmark, which is as high as the window so the content scrolls inside it.
//
// Page: <PageHeader> (title, description, way back, actions, path) and <PageBody>.

/** The navigation beside the page. It draws its children as they are: the sidebar brings its own layout. */
export function PageNavigation({ children }: { children: ReactNode }) {
  return <>{children}</>;
}

/** The bar a phone shows above the page in place of the sidebar. */
export function PageMobileNavigation({ className, children }: { className?: string; children: ReactNode }) {
  return <header className={cn('bg-background flex h-14 shrink-0 items-center border-b px-4 md:hidden', className)}>{children}</header>;
}

const isPart = (node: ReactNode, part: unknown): node is ReactElement => isValidElement(node) && node.type === part;

/** `style` names the layout; the sidebar layout is the only one. */
export function Page({ className, children }: { style?: 'sidebar'; className?: string; children: ReactNode }) {
  const parts = Children.toArray(children);
  const navigation = parts.filter((part) => isPart(part, PageNavigation));
  const mobileNavigation = parts.filter((part) => isPart(part, PageMobileNavigation));
  const content = parts.filter((part) => !isPart(part, PageNavigation) && !isPart(part, PageMobileNavigation));
  return (
    <div className={cn('bg-background text-foreground flex h-svh w-full overflow-hidden', className)}>
      {navigation}
      <div className="flex h-full min-w-0 flex-1 flex-col">
        {mobileNavigation}
        <main className="flex min-h-0 flex-1 flex-col">{content}</main>
      </div>
    </div>
  );
}

export function PageHeader(props: {
  title?: ReactNode;
  description?: ReactNode;
  /** The way back to the page above, drawn before the title. */
  backButton?: ReactNode;
  /** The path of the page. The bar above the page shows it when the frame has one; else it stands above the title. */
  breadcrumbs?: ReactNode;
  className?: string;
  /** The actions of the page, drawn at the end of the header. */
  children?: ReactNode;
  /** Personal /home list pages: header with sidebar trigger and description above the title. */
  displaySidebarTrigger?: boolean;
}) {
  if (props.displaySidebarTrigger) {
    return (
      <div className={cn('flex flex-col gap-y-3 py-5 lg:px-4', props.className)}>
        {props.breadcrumbs ? (
          <PageTopBarPath className="text-muted-foreground w-full min-w-0 text-sm">{props.breadcrumbs}</PageTopBarPath>
        ) : null}
        <div data-slot="page-header" className="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
          <div className="flex min-w-0 flex-1 flex-col gap-y-2">
            <div className="flex min-w-0 items-center gap-x-2.5">
              {props.backButton}
              <PageHeaderSidebarTrigger />
              {props.description ? (
                <p className="text-muted-foreground text-xs leading-none font-normal">{props.description}</p>
              ) : null}
            </div>
            {props.title ? (
              <h1 className="text-foreground text-base leading-none font-bold tracking-tight break-words">{props.title}</h1>
            ) : null}
          </div>
          {props.children ? (
            <div data-slot="page-header-actions" className="flex shrink-0 flex-wrap items-center gap-2">
              {props.children}
            </div>
          ) : null}
        </div>
      </div>
    );
  }

  return (
    <>
      {props.breadcrumbs ? <PageTopBarPath>{props.breadcrumbs}</PageTopBarPath> : null}
      <div data-slot="page-header" className={cn('flex flex-wrap items-start justify-between gap-x-6 gap-y-3', props.className)}>
        <div className="flex min-w-0 items-start gap-2">
          {props.backButton}
          <div className="flex min-w-0 flex-col gap-1">
            {props.title ? <h1 className="text-foreground text-xl leading-7 font-semibold tracking-tight break-words">{props.title}</h1> : null}
            {props.description ? <p className="text-muted-foreground text-sm">{props.description}</p> : null}
          </div>
        </div>
        {props.children ? (
          <div data-slot="page-header-actions" className="flex shrink-0 flex-wrap items-center gap-2">
            {props.children}
          </div>
        ) : null}
      </div>
    </>
  );
}

export function PageBody({ className, children }: { className?: string; children?: ReactNode }) {
  return (
    <div data-slot="page-body" className={cn('flex w-full min-w-0 flex-1 flex-col', className)}>
      {children}
    </div>
  );
}
