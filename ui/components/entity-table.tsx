'use client';

import { useState } from 'react';
import type { ComponentProps } from 'react';

import { ColumnDef } from '@tanstack/react-table';

import { DataTable } from '~/components/app/data-table';

import { ConfirmDeleteModal } from './confirm-delete-modal';
import { ConfirmDuplicateModal } from './confirm-duplicate-modal';

export interface EntityTableProps<T extends { id: string | null }> {
  data: T[];
  page: number;
  pageSize: number;
  pageCount: number;

  // Actions. Both optional: a read-only list (e.g. a platform-managed catalog)
  // passes neither, and the corresponding modal is simply never rendered.
  /**
   * May throw `DeleteNeedsConfirmationError`; the dialog then offers "Delete
   * anyway" and calls this again with `{ force: true }` (#1236).
   */
  onDeleteAction?: (id: string, options?: { force?: boolean }) => Promise<void>;
  onDuplicateAction?: (id: string) => Promise<void>;

  // Column definition factory
  columns: (actions: {
    onDelete: (item: T) => void;
    onDuplicate: (item: T) => void;
  }) => ColumnDef<T>[];

  // Translations and Text
  entityType?: string;
  translationNamespace: string;
  deleteTitleKey?: string;
  deleteDescriptionKey?: string;

  // Helper to get name from entity if property is not 'name'
  getEntityName?: (item: T) => string;

  /** Forwarded to the underlying {@link DataTable} `<table>` (e.g. `data-test`). */
  tableProps?: ComponentProps<typeof DataTable>['tableProps'];
}

export function EntityTable<T extends { id: string | null }>({
  data,
  page,
  pageSize,
  pageCount,
  onDeleteAction,
  onDuplicateAction,
  columns,
  entityType = 'Item',
  translationNamespace,
  deleteTitleKey,
  deleteDescriptionKey,
  getEntityName,
  tableProps,
}: EntityTableProps<T>) {
  const [duplicateItem, setDuplicateItem] = useState<T | null>(null);
  const [deleteItem, setDeleteItem] = useState<T | null>(null);

  // Helper to resolve entity name safely
  const resolveName = (item: T) => {
    if (getEntityName) return getEntityName(item);
    const typedItem = item as Record<string, unknown>;
    const name = typedItem['name'];
    if (typeof name === 'string' && name.length > 0) {
      return name;
    }
    const label = typedItem['label'];
    if (typeof label === 'string' && label.length > 0) {
      return label;
    }
    return 'Unknown';
  };

  // Generate columns with access to local state setters
  const tableColumns = columns({
    onDelete: setDeleteItem,
    onDuplicate: setDuplicateItem,
  });

  return (
    <>
      <DataTable
        data={data}
        pageIndex={page - 1}
        pageSize={pageSize}
        pageCount={pageCount}
        columns={tableColumns}
        tableProps={tableProps}
      />

      {/* Duplicate Modal */}
      {duplicateItem && onDuplicateAction && (
        <ConfirmDuplicateModal
          entityName={resolveName(duplicateItem)}
          entityType={entityType}
          translationNamespace={translationNamespace}
          onConfirm={async () => {
            if (duplicateItem.id) {
              await onDuplicateAction(duplicateItem.id);
            }
          }}
          key={`duplicate-${duplicateItem.id}`}
          onOpenChange={(open) => {
            if (!open) setDuplicateItem(null);
          }}
        />
      )}

      {/* Delete Modal */}
      {deleteItem && onDeleteAction && (
        <ConfirmDeleteModal
          entity={{
            id: deleteItem.id,
            name: resolveName(deleteItem),
          }}
          entityType={entityType}
          translationNamespace={translationNamespace}
          titleKey={deleteTitleKey}
          descriptionKey={deleteDescriptionKey}
          onDelete={onDeleteAction}
          key={`delete-${deleteItem.id}`}
          onOpenChangeAction={(open) => {
            if (!open) setDeleteItem(null);
          }}
        />
      )}
    </>
  );
}
