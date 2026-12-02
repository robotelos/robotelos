'use client';

/*
 * The filter bar of the OAuth client list: search and status, kept in the URL so a filtered view can be linked and
 * reloaded. There is no registered-on picker: Keycloak does not keep when a client registered.
 */
import { TableFilterSelect, TableFilterText, TableFiltersBar } from '~/components/app/table-filters';

export function OAuthClientsFilters({
  statusOptions,
  searchPlaceholder,
}: {
  statusOptions: ReadonlyArray<{ value: string; label: string }>;
  searchPlaceholder: string;
}) {
  return (
    <TableFiltersBar className="flex flex-col gap-4 sm:flex-row sm:items-center">
      <TableFilterText
        paramName="query"
        placeholder={searchPlaceholder}
        className="max-w-md flex-1"
      />

      <TableFilterSelect
        paramName="status"
        options={[...statusOptions]}
        placeholder="Any status"
        className="w-full sm:w-[180px]"
      />
    </TableFiltersBar>
  );
}