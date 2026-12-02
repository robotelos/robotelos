'use client';

import { SectionFrameMarksProvider } from '~/components/section-frame';
import { type ReactNode, createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, useTransition } from 'react';
import { ConflictDialog } from '~/components/app/conflict-dialog';
import { useRouter } from 'next/navigation';
import { deepEqual } from '~/lib/utils/deep-equal';
import { useTranslation } from 'react-i18next';
import { useOptimisticLocking } from '../../../../../hooks/use-optimistic-locking';
import { toast } from 'sonner';
import { buildUpdateAgentInput } from '../../../agent/_lib/build-update-agent-input';
import { updateAgentAction } from '../../../agent/_lib/server/actions/update-agent';
import { type AgentEditSnapshot, type AgentSaveResult, type StoredAgentEdits, afterSave, agentEditStorageKey, changedFields, pagesWithChanges, parseStoredAgentEdits, rebaseEdits, serializeAgentEdits } from '../_lib/agent-edit-session';
import { agentPageOfField } from '../_lib/agent-field-pages';

/**
 * An agent's unsaved changes, kept while you move between its pages and saved
 * together (#1880). The agent's layout holds them, so they outlive the page
 * they were made on; the browser tab keeps them across a reload. Pages read
 * and write the edited state here; the save bar saves it, whichever page is
 * open.
 */
interface AgentEditSession {
  /** The edited state, or null until a page has handed over the saved one. */
  current: AgentEditSnapshot | null;
  saved: AgentEditSnapshot | null;
  /** The pages (menu entry ids) that hold changes, in field order. */
  pages: string[];
  /** A page hands over the saved state it loaded. */
  register: (saved: AgentEditSnapshot) => void;
  update: (change: (current: AgentEditSnapshot) => AgentEditSnapshot) => void;
  discard: () => void;
  save: () => void;
  saving: boolean;
}

const AgentEditSessionContext = createContext<AgentEditSession | null>(null);

export function useAgentEditSession(): AgentEditSession {
  const session = useContext(AgentEditSessionContext);
  if (!session) {
    throw new Error('useAgentEditSession needs an AgentEditSessionProvider');
  }
  return session;
}

function readStored(key: string): StoredAgentEdits | null {
  try {
    return parseStoredAgentEdits(window.sessionStorage.getItem(key));
  } catch {
    // A private window or blocked site data: changes live for this page only.
    return null;
  }
}

function writeStored(key: string, edits: StoredAgentEdits | null) {
  try {
    if (edits) window.sessionStorage.setItem(key, serializeAgentEdits(edits));
    else window.sessionStorage.removeItem(key);
  } catch {
    // As above: nothing is lost but the reload.
  }
}

export function AgentEditSessionProvider(props: {
  account: string;
  agentId: string;
  userId: string;
  /** Where this agent's pages live: leaving it asks first. */
  agentBasePath: string;
  children: ReactNode;
}) {
  const { t } = useTranslation('agent');
  const router = useRouter();
  const [, startTransition] = useTransition();
  const storageKey = agentEditStorageKey({
    account: props.account,
    agentId: props.agentId,
    userId: props.userId,
  });
  const [edits, setEdits] = useState<StoredAgentEdits | null>(null);

  // After mount only, so the server's page and the first client render agree.
  // A page registers its saved state before this runs (child effects first),
  // so stored changes are laid over what the page loaded.
  useEffect(() => {
    const stored = readStored(storageKey);
    if (!stored) return;
    // eslint-disable-next-line react-hooks/set-state-in-effect -- browser storage is read after hydration, so the server's page and the first client render agree
    setEdits((registered) => {
      if (!registered) return stored;
      return {
        saved: registered.saved,
        current: deepEqual(stored.saved, registered.saved)
          ? stored.current
          : rebaseEdits(stored.saved, stored.current, registered.saved),
      };
    });
  }, [storageKey]);

  const changed = useMemo(
    () => (edits ? changedFields(edits.saved, edits.current) : []),
    [edits],
  );
  const pages = useMemo(
    () => pagesWithChanges(changed, agentPageOfField),
    [changed],
  );

  useEffect(() => {
    writeStored(storageKey, edits && changed.length > 0 ? edits : null);
  }, [storageKey, edits, changed.length]);

  const register = useCallback((saved: AgentEditSnapshot) => {
    setEdits((previous) => {
      if (!previous) return { saved, current: saved };
      if (deepEqual(previous.saved, saved)) return previous;
      // The saved state moved on (a save, someone else's): keep the changes.
      return {
        saved,
        current: rebaseEdits(previous.saved, previous.current, saved),
      };
    });
  }, []);

  const update = useCallback(
    (change: (current: AgentEditSnapshot) => AgentEditSnapshot) => {
      setEdits((previous) =>
        previous ? { ...previous, current: change(previous.current) } : null,
      );
    },
    [],
  );

  const discard = useCallback(() => {
    setEdits((previous) =>
      previous ? { saved: previous.saved, current: previous.saved } : null,
    );
  }, []);

  // What the last save sent, and the version a conflict reported: after a
  // save only what was sent counts as saved (review H3), and "save anyway"
  // builds on the version that is there now.
  const submittedRef = useRef<AgentEditSnapshot | null>(null);
  // The state the changes were made on: it tells whether the record of the
  // agent, its working draft or both are written.
  const savedRef = useRef<AgentEditSnapshot | null>(null);
  useEffect(() => {
    savedRef.current = edits?.saved ?? null;
  }, [edits]);
  const conflictVersionRef = useRef<number | null>(null);

  const {
    handleSave,
    isPending: saving,
    conflict,
    showConflictDialog,
    setShowConflictDialog,
    handleForceSave,
    handleCancel,
    handleRefresh,
  } = useOptimisticLocking({
    onSave: async (snapshot: AgentEditSnapshot, forceSave = false) => {
      submittedRef.current = snapshot;
      const conflictVersion = conflictVersionRef.current;
      const toSend =
        forceSave && conflictVersion !== null
          ? {
              ...snapshot,
              config: {
                ...snapshot.config,
                agent_record_version: conflictVersion,
              },
            }
          : snapshot;
      // A refusal the person can fix, e.g. a name another agent in this
      // project already has (#1115), is returned as data, and the hook of
      // optimistic locking shows it as the toast.
      return updateAgentAction(
        props.account,
        buildUpdateAgentInput(toSend, savedRef.current),
        forceSave,
      );
    },
    onSuccess: (result) => {
      const data =
        result && typeof result === 'object' && 'data' in result
          ? ((result as { data?: AgentSaveResult | null }).data ?? {})
          : {};
      const submitted = submittedRef.current;
      conflictVersionRef.current = null;
      setEdits((previous) =>
        previous
          ? afterSave({
              submitted: submitted ?? previous.current,
              current: previous.current,
              result: data,
            })
          : null,
      );
      router.refresh();
    },
    onSuccessMessage: t('unsavedChanges.saved'),
    entityName: 'agent',
  });

  const save = useCallback(() => {
    if (!edits) return;
    const name = edits.current.config.name;
    if (typeof name !== 'string' || !name.trim()) {
      toast.error(t('agentNameRequired', { defaultValue: 'Name is required' }));
      return;
    }
    startTransition(async () => {
      try {
        await handleSave(edits.current);
      } catch (error) {
        console.error('Failed to save the agent:', error);
      }
    });
  }, [edits, handleSave, t]);

  useEffect(() => {
    conflictVersionRef.current = conflict?.currentData.version ?? null;
  }, [conflict]);

  // "Reload": take the latest saved state and drop the changes that were
  // made on an older one; "save anyway" is the way to keep them.
  const refreshAfterConflict = useCallback(() => {
    discard();
    handleRefresh();
  }, [discard, handleRefresh]);

  const forgetStored = useCallback(
    () => writeStored(storageKey, null),
    [storageKey],
  );

  useLeaveGuard({
    active: pages.length > 0,
    agentBasePath: props.agentBasePath,
    message: t('unsavedChanges.leaveConfirm'),
    onLeave: forgetStored,
  });

  const value = useMemo(
    () => ({
      current: edits?.current ?? null,
      saved: edits?.saved ?? null,
      pages,
      register,
      update,
      discard,
      save,
      saving,
    }),
    [edits, pages, register, update, discard, save, saving],
  );

  return (
    <AgentEditSessionContext.Provider value={value}>
      <SectionFrameMarksProvider
        marked={pages}
        label={t('unsavedChanges.mark')}
      >
        {props.children}
      </SectionFrameMarksProvider>
      {conflict ? (
        <ConflictDialog
          open={showConflictDialog}
          onOpenChange={setShowConflictDialog}
          conflictData={conflict}
          onForceSave={handleForceSave}
          onCancel={handleCancel}
          onRefresh={refreshAfterConflict}
          isPending={saving}
        />
      ) : null}
    </AgentEditSessionContext.Provider>
  );
}

/**
 * Asks before leaving the agent with unsaved changes: closing or reloading
 * the tab, and following a link out of the agent's pages. Moving between its
 * own pages does not ask — the changes go along.
 */
function useLeaveGuard(input: {
  active: boolean;
  agentBasePath: string;
  message: string;
  onLeave: () => void;
}) {
  const { active, agentBasePath, message, onLeave } = input;

  useEffect(() => {
    if (!active) return;
    // Set once someone confirmed leaving: the browser does not ask again.
    let confirmedLeave = false;

    const onBeforeUnload = (event: BeforeUnloadEvent) => {
      if (confirmedLeave) return;
      event.preventDefault();
    };

    const onClick = (event: MouseEvent) => {
      if (event.defaultPrevented || event.button !== 0) return;
      if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
        return;
      }
      const anchor = (event.target as Element | null)?.closest?.('a[href]');
      if (!(anchor instanceof HTMLAnchorElement)) return;
      if (anchor.target && anchor.target !== '_self') return;
      if (!leavesAgent(anchor.href, window.location.origin, agentBasePath)) {
        return;
      }
      if (window.confirm(message)) {
        confirmedLeave = true;
        onLeave();
        return;
      }
      event.preventDefault();
      event.stopPropagation();
    };

    window.addEventListener('beforeunload', onBeforeUnload);
    document.addEventListener('click', onClick, true);
    return () => {
      window.removeEventListener('beforeunload', onBeforeUnload);
      document.removeEventListener('click', onClick, true);
    };
  }, [active, agentBasePath, message, onLeave]);
}

/** Whether following `href` leaves the agent's pages. */
export function leavesAgent(
  href: string,
  origin: string,
  agentBasePath: string,
): boolean {
  let url: URL;
  try {
    url = new URL(href, origin);
  } catch {
    return false;
  }
  if (url.origin !== origin) return true;
  return (
    url.pathname !== agentBasePath &&
    !url.pathname.startsWith(`${agentBasePath}/`)
  );
}
