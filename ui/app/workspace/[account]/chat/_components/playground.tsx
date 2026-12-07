'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { useCallback, useEffect, useRef, useState } from 'react';

import { useParams, useRouter, useSearchParams } from 'next/navigation';
import { useTranslation } from 'react-i18next';

import { Button } from '~/components/ui/button';
import { Input } from '~/components/ui/input';
import { PageBody, PageHeader } from '~/components/app/page';
import { Switch } from '~/components/ui/switch';
import { cn } from '~/lib/utils';

import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import type { ObligationView } from '~/lib/robocop/projection';

import { setLocale, t } from '../_lib/i18n';
import { usePlayground } from '../_lib/use-playground';
import { Surface } from './a2ui-surface';

const stateText = { idle: 'Connecting', connecting: 'Connecting', open: 'Connected', reconnecting: 'Reconnecting', closed: 'Closed' } as const;

export function Playground() {
  const { i18n } = useTranslation();
  setLocale(i18n.language?.startsWith('de') ? 'de' : 'en');
  const { account } = useParams<{ account: string }>();
  const router = useRouter();
  const search = useSearchParams();
  const initialId = useRef(search.get('c') ?? '').current;
  // The open conversation is in the address, so a reload or a shared link comes back to it.
  const opened = useCallback((id: string) => router.replace(`?c=${encodeURIComponent(id)}`, { scroll: false }), [router]);
  const p = usePlayground(account, initialId, opened);
  const [agentId, setAgentId] = useState('');
  const [text, setText] = useState('');
  const bottom = useRef<HTMLDivElement>(null);
  const agent = p.agents?.find((a) => a.id === agentId) ?? p.agents?.[0];

  useEffect(() => { bottom.current?.scrollIntoView?.({ block: 'end' }); }, [p.current?.messages.length, p.current?.surfaces.length]);

  const submit = async () => {
    const value = text.trim();
    if (!value || !p.currentId) return;
    setText('');
    await p.send(value);
  };

  const surfacesAfter = (anchor: string) => p.current?.surfaces.filter((s) => s.anchorEventId === anchor) ?? [];
  const known = new Set(p.current?.messages.map((m) => m.id));
  const loose = p.current?.surfaces.filter((s) => !s.anchorEventId || !known.has(s.anchorEventId)) ?? [];
  const answerLabel = (o: ObligationView) => o.options.find((x) => x.id === o.selected)?.label ?? o.selected ?? '';

  return (
    <>
      <PageHeader
        title={t('Agent Playground')}
        description={t('Talk to one of your agents. Only agents that are deployed are offered.')}
        breadcrumbs={<PageBreadcrumbItems items={[{ label: t('Agent Playground') }]} />}
      />
      <PageBody className="space-y-3">
        <div className="flex flex-wrap items-center gap-3">
          <label className="flex items-center gap-2 text-sm">
            <span className="text-muted-foreground">{t('Agent')}</span>
            <select
              data-testid="playground-agent"
              className="bg-background h-9 rounded-md border px-2 text-sm"
              value={agent?.id ?? ''}
              onChange={(e) => setAgentId(e.target.value)}
              disabled={!p.agents?.length}
            >
              {(p.agents ?? []).map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
            </select>
          </label>
          <Button data-testid="playground-new" size="sm" disabled={!agent || p.busy || p.connection !== 'open'} onClick={() => agent && p.start(agent)}>
            {t('New conversation')}
          </Button>
          <label className="ml-auto flex items-center gap-2 text-sm" title={t("Off: the agent's questions arrive as plain text and you answer by writing.")}>
            <Switch data-testid="playground-widgets" checked={p.renderWidgets} onCheckedChange={p.setRenderWidgets} />
            {t('Show widgets')}
          </label>
          <span data-testid="connection" data-state={p.connection} className={cn('text-xs', p.connection === 'open' ? 'text-green-700 dark:text-green-400' : 'text-orange-700 dark:text-orange-400')}>
            {t(stateText[p.connection])}
          </span>
        </div>

        {p.agents === null && <p className="text-sm text-muted-foreground">{t('Reading the agents')}</p>}
        {p.agentsError && <p role="alert" className="text-sm text-red-700 dark:text-red-400">{t('The agents could not be read: {reason}', { reason: p.agentsError })}</p>}
        {p.agents?.length === 0 && !p.agentsError && <p className="text-sm text-muted-foreground" data-testid="no-agents">{t('No agent is deployed, so there is nobody to talk to. Deploy an agent first.')}</p>}
        {p.agentsFromSetting && <p className="text-xs text-muted-foreground">{t('The agents come from the setting NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS, not from the deployments.')}</p>}
        {p.error && <p role="alert" data-testid="playground-error" className="text-sm text-red-700 dark:text-red-400">{p.error}</p>}

        <div className="grid h-[65vh] grid-cols-1 gap-3 md:grid-cols-[16rem_1fr]">
          <aside className="overflow-auto rounded-lg border p-2" aria-label={t('Conversations')}>
            <h2 className="text-muted-foreground px-2 pb-1 text-xs font-medium uppercase">{t('Conversations')}</h2>
            {p.threads.length === 0 && <p className="text-muted-foreground px-2 py-1 text-sm">{t('No conversations yet. Start one with an agent.')}</p>}
            <ul className="space-y-1">
              {p.threads.map((th) => (
                <li key={th.id}>
                  <button
                    type="button"
                    data-testid="thread"
                    aria-current={th.id === p.currentId}
                    onClick={() => p.open(th.id)}
                    className={cn('hover:bg-muted w-full rounded-md px-2 py-1.5 text-left text-sm', th.id === p.currentId && 'bg-muted font-medium')}
                  >
                    <span className="block truncate">{th.title}</span>
                  </button>
                </li>
              ))}
            </ul>
          </aside>

          <section className="flex min-h-0 flex-col rounded-lg border" aria-label="conversation">
            <div className="flex-1 space-y-3 overflow-auto p-3" data-testid="messages">
              {!p.current && <p className="text-sm text-muted-foreground">{t('Choose a conversation or start a new one.')}</p>}
              {p.current?.messages.map((m) => (
                <div key={m.id} className={cn('space-y-2', m.mine && 'flex flex-col items-end')}>
                  <p data-testid="message" data-mine={m.mine} className={cn('max-w-[80%] rounded-lg px-3 py-2 text-sm whitespace-pre-wrap', m.mine ? 'bg-primary text-primary-foreground' : 'bg-muted')}>{m.text}</p>
                  {surfacesAfter(m.id).map((s) => <Surface key={s.id} surface={s} disabled={p.busy} onCommand={p.answer} />)}
                </div>
              ))}
              {loose.map((s) => <Surface key={s.id} surface={s} disabled={p.busy} onCommand={p.answer} />)}
              {p.current?.obligations.filter((o) => !o.open && o.selected).map((o) => (
                <p key={o.id} data-testid="answered" className="text-xs text-muted-foreground">{t('Answered: {option}', { option: answerLabel(o) })}{o.source ? ` (${o.source})` : ''}</p>
              ))}
              <div ref={bottom} />
            </div>
            <form className="flex gap-2 border-t p-2" onSubmit={(e) => { e.preventDefault(); void submit(); }}>
              <Input data-testid="playground-input" value={text} onChange={(e) => setText(e.target.value)} placeholder={t('Write a message')} aria-label={t('Write a message')} disabled={!p.currentId || p.connection !== 'open'} />
              <Button data-testid="playground-send" type="submit" disabled={!text.trim() || !p.currentId || p.busy || p.connection !== 'open'}>{t('Send')}</Button>
            </form>
          </section>
        </div>
      </PageBody>
    </>
  );
}
