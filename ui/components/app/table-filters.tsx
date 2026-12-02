// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useEffect, useRef, useState, type ComponentProps } from 'react';

import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import { useTranslation } from 'react-i18next';

import { Button } from '~/components/ui/button';
import { Input } from '~/components/ui/input';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '~/components/ui/select';
import { cn } from '~/lib/utils';

import {
  clearFiltersHref,
  createTextFilter,
  filterHref,
  filterValue,
  hasActiveFilters,
} from './table-url-state';

/*
 * Filters above a list. Every filter stores its value in one URL query
 * parameter (`paramName`) and nowhere else: the server page reads the
 * parameter and loads the filtered list. Any change drops `page`.
 */

/** Pause in typing after which the text is written to the URL. */
const TYPING_PAUSE_MS = 300;

/** Select value that means "no filter"; a select item cannot have an empty value. */
const NO_FILTER = '__all__';

/** The row the filters sit in. The caller sets the layout through `className`. */
export function TableFiltersBar({ className, ...rest }: ComponentProps<'div'>) {
  return <div {...rest} data-slot="table-filters" className={cn(className)} />;
}

type TextFilterProps = { paramName: string; placeholder: string; className?: string };

/**
 * Free-text filter. The typed text goes to the URL when typing pauses or on
 * Enter, and Escape clears it. The behaviour lives in `createTextFilter`.
 */
export function TableFilterText({ paramName, placeholder, className }: TextFilterProps) {
  const router = useRouter();
  const pathname = usePathname();
  const search = useSearchParams();
  const urlValue = filterValue(search, paramName);

  const inputRef = useRef<HTMLInputElement>(null);

  // Remembers what the page was rendered with, for the server render where there is no window.
  const renderedAt = useRef({ pathname, search: search.toString() });
  renderedAt.current = { pathname, search: search.toString() };

  // The input is uncontrolled, so a slow navigation never overwrites text being typed.
  const [filter] = useState(() =>
    createTextFilter({
      paramName,
      initial: urlValue,
      pauseMs: TYPING_PAUSE_MS,
      // Read the live URL at write time: a select changed during the pause counts too.
      location: () =>
        typeof window === 'undefined'
          ? renderedAt.current
          : { pathname: window.location.pathname, search: window.location.search },
      // Replace, so that each pause while typing is not a step for the back button.
      replace: (href) => router.replace(href, { scroll: false }),
      setField: (text) => {
        if (inputRef.current) inputRef.current.value = text;
      },
    }),
  );

  // When the URL changes elsewhere (a clear link, the back button) the input follows.
  useEffect(() => filter.urlChanged(urlValue), [filter, urlValue]);
  useEffect(() => () => filter.dispose(), [filter]);

  return (
    <Input
      ref={inputRef}
      type="search"
      name={paramName}
      defaultValue={urlValue}
      placeholder={placeholder}
      aria-label={placeholder}
      className={className}
      onChange={(e) => filter.typed(e.target.value)}
      onKeyDown={(e) => {
        if (e.key === 'Enter') {
          e.preventDefault();
          filter.enter(e.currentTarget.value);
        }
        if (e.key === 'Escape') {
          e.preventDefault();
          filter.escape();
        }
      }}
    />
  );
}

type ClearProps = { paramNames: readonly string[]; className?: string };

/** Button that removes the listed filters from the URL; hidden while none of them has a value. */
export function TableFiltersClear({ paramNames, className }: ClearProps) {
  const { t } = useTranslation('common');
  const router = useRouter();
  const pathname = usePathname();
  const search = useSearchParams();

  if (!hasActiveFilters(search, paramNames)) return null;

  const clear = () => router.replace(clearFiltersHref(pathname, search, paramNames), { scroll: false });

  return (
    <Button type="button" variant="ghost" className={className} onClick={clear}>
      {t('tableFilters.clear', { defaultValue: 'Clear filters' })}
    </Button>
  );
}

type SelectFilterProps = {
  paramName: string;
  options: { value: string; label: string }[];
  /** Also the name of the first choice, which filters nothing (for example "All statuses"). */
  placeholder: string;
  className?: string;
};

/**
 * Filter with a fixed set of values. Picking the first choice removes the
 * parameter from the URL. A URL value that is not offered selects nothing.
 */
export function TableFilterSelect({ paramName, options, placeholder, className }: SelectFilterProps) {
  const router = useRouter();
  const pathname = usePathname();
  const search = useSearchParams();

  const urlValue = filterValue(search, paramName);
  const selected = options.some((o) => o.value === urlValue) ? urlValue : '';

  const choose = (picked: string) => {
    const next = picked === NO_FILTER ? '' : picked;
    if (next === urlValue) return;

    router.push(filterHref(pathname, search, paramName, next), { scroll: false });
  };

  return (
    <Select value={selected} onValueChange={choose}>
      <SelectTrigger className={className} aria-label={placeholder}>
        <SelectValue placeholder={placeholder} />
      </SelectTrigger>

      <SelectContent>
        <SelectItem value={NO_FILTER}>{placeholder}</SelectItem>
        {options.map(({ value, label }) => (
          <SelectItem key={value} value={value}>
            {label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
