// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { Suspense, type ComponentProps } from 'react';

import { useRouter, useSearchParams } from 'next/navigation';

import { Tabs } from '~/components/ui/tabs';

type QueryTabsProps = ComponentProps<typeof Tabs> & {
  /** Name of the URL search parameter that stores the active tab. Defaults to `tab`. */
  paramName?: string;
  /** Adjusts the search parameters just before the router navigates. */
  transformParams?: (params: URLSearchParams, value: string) => URLSearchParams;
  /** Maps a tab found in the URL to the one to show (for example a retired tab name). */
  resolveTab?: (tab: string | undefined) => string | undefined;
};

/**
 * Tabs whose active value lives in the URL. Reading search parameters needs a
 * Suspense boundary, so the fallback renders plain tabs from the props.
 */
export function QueryTabs(props: QueryTabsProps) {
  const { paramName, transformParams, resolveTab, ...tabProps } = props;

  return (
    <Suspense
      fallback={
        <Tabs
          {...tabProps}
          value={tabProps.value ?? tabProps.defaultValue}
          onValueChange={tabProps.onValueChange}
        />
      }
    >
      <UrlBoundTabs
        {...tabProps}
        paramName={paramName}
        transformParams={transformParams}
        resolveTab={resolveTab}
      />
    </Suspense>
  );
}

function UrlBoundTabs({
  paramName = 'tab',
  transformParams,
  resolveTab,
  value,
  defaultValue,
  onValueChange,
  ...rest
}: QueryTabsProps) {
  const router = useRouter();
  const search = useSearchParams();

  const fromUrl = search.get(paramName) || undefined;
  const active = resolveTab?.(fromUrl) ?? fromUrl ?? value ?? defaultValue ?? undefined;

  const select = (next: string) => {
    const params = new URLSearchParams(search.toString());
    params.set(paramName, next);

    router.push(`?${(transformParams ? transformParams(params, next) : params).toString()}`);
    onValueChange?.(next);
  };

  return <Tabs {...rest} value={active} onValueChange={select} />;
}
