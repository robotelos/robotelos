// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0
'use client';

import { type ReactNode, createContext, useContext, useId, useLayoutEffect, useState, useSyncExternalStore } from 'react';

import { useTranslation } from 'react-i18next';

import { SidebarTrigger, useSidebar } from '~/components/ui/sidebar';
import { cn } from '~/lib/utils';

import { type PathStore, createPathStore } from './page-top-path-store';

// The bar above every page: the button that folds the sidebar, and the path of the page.
//
// How the path gets here. The bar does not hand out a place in its markup for pages to fill. Instead the provider owns a
// small store (page-top-path-store.ts). A page calls <PageTopBarPath> with its path; that puts the path in the store under
// the page's own key, and takes it out when the page goes away. The bar subscribes to the store and draws the newest path,
// or the one it was given as a fallback. So the page and the bar only share data, never DOM, and the path is drawn once,
// inside the bar, in the bar's own React tree (so the workspace and router context the path needs is the bar's).
//
// Server and first paint: the store is empty on the server and during hydration (the server snapshot is always "no path"),
// so the HTML holds the fallback only and hydration matches. The page puts its path in with a layout effect, which runs
// before the browser paints, so the fallback and the page's path are never seen together.

const PathStoreContext = createContext<PathStore | null>(null);

/** Gives the bar and the pages below it one store. A store per provider keeps paths from one request or tab from reaching another. */
export function PageTopBarProvider({ children }: { children: ReactNode }) {
  const [store] = useState(createPathStore);
  return <PathStoreContext.Provider value={store}>{children}</PathStoreContext.Provider>;
}

const nothing = () => null;

function ShownPath({ store, fallback }: { store: PathStore; fallback: ReactNode }) {
  const registered = useSyncExternalStore(store.subscribe, store.current, nothing);
  return <>{registered ?? fallback}</>;
}

/** The bar. `path` is shown while no page has put in a path of its own. It needs a `PageTopBarProvider` and a sidebar provider above it. */
export function PageTopBar({ path, className }: { path: ReactNode; className?: string }) {
  const store = useContext(PathStoreContext);
  const { open } = useSidebar();
  const { t } = useTranslation('common');

  return (
    <header className={cn('bg-background flex h-12 shrink-0 items-center gap-2 border-b px-4', className)}>
      <SidebarTrigger aria-label={open ? t('common:collapseSidebar') : t('common:expandSidebar')} aria-expanded={open} />
      <div className="flex min-w-0 flex-1 items-center">{store ? <ShownPath store={store} fallback={path} /> : path}</div>
    </header>
  );
}

/**
 * The path of a page. Under a bar it goes to the bar and this draws nothing; with no bar above, it is drawn where it stands.
 */
export function PageTopBarPath({ children, className }: { children: ReactNode; className?: string }) {
  const store = useContext(PathStoreContext);
  if (!store) return <div className={className}>{children}</div>;
  return <Registration store={store}>{children}</Registration>;
}

function Registration({ store, children }: { store: PathStore; children: ReactNode }) {
  const key = useId();

  // Runs before paint on every change of the path, so the bar always shows the page's current path.
  useLayoutEffect(() => {
    store.put(key, children);
  }, [store, key, children]);

  // Separate on purpose (and also before paint, so a path never outlives its page by a frame): it is taken out only when the page goes away, not on each change, so a path that changes
  // keeps its place in the order.
  useLayoutEffect(() => () => store.drop(key), [store, key]);

  return null;
}
