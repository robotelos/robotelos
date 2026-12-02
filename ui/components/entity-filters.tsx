'use client';

import { ReactNode } from 'react';

import { TableFilterSelect, TableFilterText, TableFiltersBar } from '~/components/app/table-filters';
import { cn } from '~/lib/utils';

export interface FilterDropdownProps {
  paramName: string;
  options: { value: string; label: string }[];
  placeholder: string;
}

export function EntityFilters({
  searchParamName = 'query',
  searchPlaceholder,
  filters = [],
  children,
  className,
}: {
  searchParamName?: string;
  searchPlaceholder?: string;
  filters?: FilterDropdownProps[];
  children?: ReactNode;
  className?: string;
}) {
  return (
    <TableFiltersBar
      className={cn('flex flex-col gap-4 sm:flex-row', className)}
    >
      {searchPlaceholder && (
        <TableFilterText
          paramName={searchParamName}
          placeholder={searchPlaceholder}
          className="max-w-md flex-1"
        />
      )}

      {filters.map((filter) => (
        <TableFilterSelect
          key={filter.paramName}
          paramName={filter.paramName}
          options={filter.options}
          placeholder={filter.placeholder}
          className="w-[200px]"
        />
      ))}

      {children}
    </TableFiltersBar>
  );
}
