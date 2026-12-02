'use client';

import { type ReactNode, useMemo, useState, useTransition } from 'react';

import { Trash2 } from 'lucide-react';

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '~/components/ui/alert-dialog';
import { Button } from '~/components/ui/button';
import { Checkbox } from '~/components/ui/checkbox';
import { toast } from 'sonner';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '~/components/ui/table';

/**
 * The table both OAuth client lists share (#1316): the MCP clients on the admin
 * page and a team's Service Account clients. Selection, the batch toolbar, the
 * confirmation and the batch limit live here; what a row shows and which
 * actions exist are the caller's.
 *
 * A self-registering client chooses its own name, and that endpoint is
 * unauthenticated, so every list using this can be flooded: the batch limit
 * keeps "select all" from building a request the server refuses.
 */
export type OAuthClientTableColumn<Row> = {
  header: ReactNode;
  className?: string;
  cell: (row: Row) => ReactNode;
};

export type OAuthClientBulkAction<Row> = {
  id: string;
  label: string;
  icon: ReactNode;
  variant?: 'outline' | 'ghost';
  destructive?: boolean;
  dataTest: string;
  /** Rows the action applies to; others in the selection are left alone. */
  appliesTo?: (row: Row) => boolean;
  /** Asked before running. Without it the action runs on click. */
  confirm?: {
    title: (count: number) => string;
    description: (rows: readonly Row[]) => ReactNode;
    confirmLabel: string;
    dataTest: string;
  };
  /** Runs the action; resolves to the message shown on success. */
  run: (rows: readonly Row[]) => Promise<string>;
};

export function OAuthClientTable<Row>(props: {
  rows: readonly Row[];
  getId: (row: Row) => string;
  getLabel: (row: Row) => string;
  columns: ReadonlyArray<OAuthClientTableColumn<Row>>;
  bulkActions: ReadonlyArray<OAuthClientBulkAction<Row>>;
  /** The bulk action a row's trash button runs on that row alone. */
  deleteActionId?: string;
  /**
   * A row's own buttons. `request` runs one of the batch actions on this row
   * alone — with its confirmation, and leaving the selection as it is.
   */
  rowActions?: (
    row: Row,
    state: { busy: boolean; request: (actionId: string) => void },
  ) => ReactNode;
  rowDataTest?: (row: Row) => string;
  maxBatch: number;
  emptyMessage: string;
  dataTest: string;
  selectAllDataTest: string;
  /** Busy from outside, for example while the caller reloads. */
  disabled?: boolean;
  onError: (error: unknown) => void;
}) {
  const { rows, getId } = props;
  const [selectedIds, setSelectedIds] = useState<ReadonlySet<string>>(
    () => new Set(),
  );
  // The action awaiting confirmation, and the row it is for when a row's own
  // button asked; without one it applies to the selection.
  const [confirming, setConfirming] = useState<{
    actionId: string;
    row?: Row;
  } | null>(null);
  const [pending, startTransition] = useTransition();
  const busy = pending || Boolean(props.disabled);

  // `rows` is what the viewer can currently see. Intersecting with it means a
  // batch action never touches a client that a filter hid while it was still
  // selected.
  const selection = useMemo(
    () => rows.filter((row) => selectedIds.has(getId(row))),
    [rows, selectedIds, getId],
  );

  // Forget ids the current filter hides, so a row selected and then filtered
  // away does not come back already checked when the filter is widened again.
  // Adjusted during render rather than in an effect to avoid a second render.
  const rowsKey = rows.map(getId).join('\n');
  const [lastRowsKey, setLastRowsKey] = useState(rowsKey);
  if (rowsKey !== lastRowsKey) {
    setLastRowsKey(rowsKey);
    if (selection.length !== selectedIds.size) {
      setSelectedIds(new Set(selection.map(getId)));
    }
  }

  const selectedCount = selection.length;
  const allSelected = rows.length > 0 && selectedCount === rows.length;
  const someSelected = selectedCount > 0 && !allSelected;
  const confirmingAction = props.bulkActions.find(
    (action) => action.id === confirming?.actionId,
  );
  const confirmingRows = confirmingAction
    ? targets(confirmingAction, confirming?.row)
    : [];

  function setRowSelected(id: string, selected: boolean) {
    setSelectedIds((current) => {
      const next = new Set(current);
      if (selected) next.add(id);
      else next.delete(id);
      return next;
    });
  }

  function targets(action: OAuthClientBulkAction<Row>, row?: Row) {
    const base = row ? [row] : selection;
    return action.appliesTo ? base.filter(action.appliesTo) : base;
  }

  function run(action: OAuthClientBulkAction<Row>, row?: Row) {
    const chosen = targets(action, row);
    if (chosen.length === 0) return;
    if (chosen.length > props.maxBatch) {
      toast.error(
        `Select at most ${props.maxBatch} clients at a time — narrow the filter first.`,
      );
      return;
    }
    startTransition(async () => {
      try {
        toast.success(await action.run(chosen));
        if (row) {
          // A row's own action leaves the rest of the selection alone.
          const done = getId(row);
          setSelectedIds((current) => {
            const next = new Set(current);
            next.delete(done);
            return next;
          });
        } else {
          setSelectedIds(new Set());
        }
      } catch (error) {
        props.onError(error);
      }
    });
  }

  function start(action: OAuthClientBulkAction<Row>, row?: Row) {
    if (action.confirm) setConfirming({ actionId: action.id, row });
    else run(action, row);
  }

  function request(actionId: string, row: Row) {
    const action = props.bulkActions.find((item) => item.id === actionId);
    if (action) start(action, row);
  }

  const deleteAction = props.bulkActions.find(
    (action) => action.id === props.deleteActionId,
  );

  return (
    <div className="space-y-4">
      <div className="flex min-h-9 flex-wrap items-center justify-between gap-2">
        <div className="text-muted-foreground text-sm">
          {selectedCount > 0
            ? `${selectedCount} of ${rows.length} selected`
            : `${rows.length} ${rows.length === 1 ? 'client' : 'clients'}`}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {props.bulkActions.map((action) => (
            <Button
              key={action.id}
              type="button"
              size="sm"
              variant={action.variant ?? 'outline'}
              className={
                action.destructive
                  ? 'text-destructive hover:text-destructive gap-1.5'
                  : 'gap-1.5'
              }
              disabled={targets(action).length === 0 || busy}
              onClick={() => start(action)}
              data-test={action.dataTest}
            >
              {action.icon}
              {action.label}
            </Button>
          ))}
        </div>
      </div>

      <Table data-test={props.dataTest}>
        <TableHeader>
          <TableRow>
            <TableHead className="w-[42px]">
              <Checkbox
                aria-label="Select all listed clients"
                checked={
                  allSelected ? true : someSelected ? 'indeterminate' : false
                }
                disabled={rows.length === 0}
                onCheckedChange={(checked) =>
                  setSelectedIds(
                    checked === true ? new Set(rows.map(getId)) : new Set(),
                  )
                }
                data-test={props.selectAllDataTest}
              />
            </TableHead>
            {props.columns.map((column, index) => (
              <TableHead key={index} className={column.className}>
                {column.header}
              </TableHead>
            ))}
            <TableHead className="text-right">Actions</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.length === 0 ? (
            <TableRow>
              <TableCell
                colSpan={props.columns.length + 2}
                className="text-muted-foreground text-sm"
              >
                {props.emptyMessage}
              </TableCell>
            </TableRow>
          ) : (
            rows.map((row) => {
              const id = getId(row);
              const selected = selectedIds.has(id);
              return (
                <TableRow
                  key={id}
                  data-state={selected ? 'selected' : undefined}
                  data-test={props.rowDataTest?.(row)}
                >
                  <TableCell>
                    <Checkbox
                      aria-label={`Select ${props.getLabel(row)}`}
                      checked={selected}
                      onCheckedChange={(checked) =>
                        setRowSelected(id, checked === true)
                      }
                    />
                  </TableCell>
                  {props.columns.map((column, index) => (
                    <TableCell key={index} className={column.className}>
                      {column.cell(row)}
                    </TableCell>
                  ))}
                  <TableCell className="text-right">
                    <div className="flex justify-end gap-2">
                      {props.rowActions?.(row, {
                        busy,
                        request: (actionId) => request(actionId, row),
                      })}
                      {deleteAction ? (
                        <Button
                          size="sm"
                          variant="ghost"
                          className="text-destructive hover:text-destructive"
                          disabled={busy}
                          aria-label={`Delete ${props.getLabel(row)}`}
                          onClick={() => start(deleteAction, row)}
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </Button>
                      ) : null}
                    </div>
                  </TableCell>
                </TableRow>
              );
            })
          )}
        </TableBody>
      </Table>

      <AlertDialog
        open={confirmingAction !== undefined}
        onOpenChange={(open) => !open && setConfirming(null)}
      >
        <AlertDialogContent>
          {confirmingAction?.confirm ? (
            <>
              <AlertDialogHeader>
                <AlertDialogTitle>
                  {confirmingAction.confirm.title(confirmingRows.length)}
                </AlertDialogTitle>
                <AlertDialogDescription>
                  {confirmingAction.confirm.description(confirmingRows)}
                </AlertDialogDescription>
              </AlertDialogHeader>
              <AlertDialogFooter>
                <AlertDialogCancel>Cancel</AlertDialogCancel>
                <AlertDialogAction
                  onClick={() => run(confirmingAction, confirming?.row)}
                  data-test={confirmingAction.confirm.dataTest}
                >
                  {confirmingAction.confirm.confirmLabel}
                </AlertDialogAction>
              </AlertDialogFooter>
            </>
          ) : null}
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
