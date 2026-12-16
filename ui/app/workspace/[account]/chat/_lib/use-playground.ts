'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { useCallback, useEffect, useReducer, useRef, useState } from 'react';

import { RoboCoPClient, CommandRefused, type ConnectionState } from '~/lib/robocop/client';
import type { ConversationProjection } from '~/lib/robocop/projection';
import type { SurfaceCommand } from '~/lib/robocop/a2ui';
import { A2UI_10, type ClientCapabilities } from '~/lib/robocop/types';

import { configuredAgents, playableAgents, type PlayableAgent } from './agents';
import { t } from './i18n';
import { addThread, browserStore, readThreads, type Thread } from './threads';
import { tokenSource } from '../../../../../lib/conversation-token';

/** What a page that draws widgets reports, and what one that does not report. */
export const capabilitiesFor = (renderWidgets: boolean): ClientCapabilities => ({ ui: { surfaces: renderWidgets ? [A2UI_10] : [] } });

export type Playground = {
  connection: ConnectionState;
  agents: PlayableAgent[] | null; // null while they are being read
  agentsFromSetting: boolean;
  agentsError: string;
  threads: Thread[];
  current: ConversationProjection | null;
  currentId: string;
  renderWidgets: boolean;
  busy: boolean;
  error: string;
  setRenderWidgets: (on: boolean) => void;
  start: (agent: PlayableAgent) => Promise<void>;
  open: (id: string) => Promise<void>;
  send: (text: string) => Promise<void>;
  answer: (command: SurfaceCommand) => Promise<void>;
};

const explain = (e: unknown) => (e instanceof Error ? e.message : String(e));

/** usePlayground holds the connection to the protocol server, the agents to talk to, the earlier conversations and the one that is open. */
export function usePlayground(accountId: string, initialId: string, onOpened: (id: string) => void): Playground {
  const [, bump] = useReducer((n: number) => n + 1, 0);
  const clientRef = useRef<RoboCoPClient | null>(null);
  const [agents, setAgents] = useState<PlayableAgent[] | null>(null);
  const [agentsError, setAgentsError] = useState('');
  const [agentsFromSetting, setFromSetting] = useState(false);
  const [threads, setThreads] = useState<Thread[]>([]);
  const [currentId, setCurrentId] = useState('');
  const [renderWidgets, setRender] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const renderRef = useRef(true);

  const client = useCallback((): RoboCoPClient => {
    if (!clientRef.current) throw new Error('not connected yet');
    return clientRef.current;
  }, []);

  const open = useCallback(async (id: string) => {
    setError('');
    try {
      await client().follow(id);
      setCurrentId(id);
      onOpened(id);
    } catch (e) {
      setError(t('The conversation could not be opened: {reason}', { reason: explain(e) }));
    }
  }, [client, onOpened]);

  // The connection lives as long as the page. The widgets setting is read when it starts and told to the server when it changes.
  useEffect(() => {
    const c = new RoboCoPClient({ token: tokenSource(accountId), capabilities: capabilitiesFor(renderRef.current), name: 'robotelos-ui-playground' });
    clientRef.current = c;
    const off = c.onChange(bump);
    setThreads(readThreads(browserStore(), accountId));
    c.start().then(() => (initialId ? open(initialId) : undefined)).catch((e) => setError(explain(e)));
    return () => {
      off();
      c.close();
      clientRef.current = null;
    };
    // The connection is made once per account; the conversation named in the address is opened by this first start only.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [accountId]);

  useEffect(() => {
    const fromSetting = configuredAgents(process.env.NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS);
    if (fromSetting) {
      setFromSetting(true);
      setAgents(fromSetting);
      return;
    }
    const ac = new AbortController();
    playableAgents(accountId, ac.signal).then(setAgents).catch((e) => { if (!ac.signal.aborted) { setAgentsError(explain(e)); setAgents([]); } });
    return () => ac.abort();
  }, [accountId]);

  const guard = useCallback(async (job: () => Promise<void>, failure: (reason: string) => string) => {
    setBusy(true);
    setError('');
    try {
      await job();
    } catch (e) {
      setError(e instanceof CommandRefused && e.stale ? t('That question was answered already.') : failure(explain(e)));
    } finally {
      setBusy(false);
    }
  }, []);

  return {
    connection: clientRef.current?.connection ?? 'connecting',
    agents, agentsFromSetting, agentsError, threads, currentId, renderWidgets, busy, error,
    current: currentId ? clientRef.current?.conversation(currentId) ?? null : null,
    open,
    setRenderWidgets: (on) => {
      renderRef.current = on;
      setRender(on);
      void clientRef.current?.updateCapabilities(capabilitiesFor(on)).catch((e) => setError(explain(e)));
    },
    start: (agent) => guard(async () => {
      const title = `${agent.name} · ${new Date().toLocaleString()}`;
      const id = await client().createConversation(agent.id, title);
      setThreads(addThread(browserStore(), accountId, { id, agentId: agent.id, agentName: agent.name, title, startedAt: new Date().toISOString() }));
      await client().follow(id);
      setCurrentId(id);
      onOpened(id);
    }, (reason) => t('The conversation could not be opened: {reason}', { reason })),
    send: (text) => guard(async () => { await client().send(currentId, text); }, (reason) => t('The message was not sent: {reason}', { reason })),
    answer: (command) => guard(async () => {
      if (command.kind === 'choose') await client().choose(currentId, command.obligationId, command.optionId);
      else await client().decide(currentId, command.obligationId, command.approve);
    }, (reason) => t('The message was not sent: {reason}', { reason })),
  };
}
