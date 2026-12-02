'use client';

import { type ReactNode, createContext, useContext } from 'react';

/**
 * What every path bar starts with (#1800): in a workspace, its switcher. The
 * workspace's layout provides it once, so no page has to pass it, and a page
 * outside a workspace (the personal home) simply has none.
 */
const PathRootContext = createContext<ReactNode>(null);

export function PathRootProvider(props: {
  root: ReactNode;
  children: ReactNode;
}) {
  return (
    <PathRootContext.Provider value={props.root}>
      {props.children}
    </PathRootContext.Provider>
  );
}

export function usePathRoot(): ReactNode {
  return useContext(PathRootContext);
}
