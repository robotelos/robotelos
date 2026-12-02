// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useState, type PropsWithChildren } from 'react';

import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

// A non-zero stale time keeps the client from refetching data that the
// server render has just delivered.
const STALE_AFTER_MS = 60_000;

function createClient() {
  return new QueryClient({
    defaultOptions: { queries: { staleTime: STALE_AFTER_MS } },
  });
}

export function ReactQueryProvider({ children }: PropsWithChildren) {
  // useState keeps one client per browser session, not one per render.
  const [client] = useState(createClient);

  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}
