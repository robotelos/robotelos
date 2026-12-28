import {Fragment, useEffect, useRef, useState} from 'react'
import {CreateConversation, Reconnect, Send, Subscribe, SurfaceAction} from '../wailsjs/go/main/Hub'
import {A2uiSurface} from './A2uiSurface'
import {main} from '../wailsjs/go/models'
import {Progress, Surface, View} from './types'
import {EventsOn} from '../wailsjs/runtime/runtime'

interface Props {
    session: main.SessionInfo
    visible: boolean
    conversations: string[]
    forcedConv?: string
    onCursor: (sessionId: string, conversationId: string, seq: number) => void
}

export function ClientTab({session, visible, conversations, forcedConv, onCursor}: Props) {
    const [views, setViews] = useState<Record<string, View>>({})
    const [conv, setConv] = useState('')
    const [text, setText] = useState('')
    const [agent, setAgent] = useState('mock')
    const [error, setError] = useState('')
    const [last, setLast] = useState('')
    const [renderUi, setRenderUi] = useState(true)
    const chatEnd = useRef<HTMLDivElement>(null)
    // A live status line: shown while fresh, never part of the conversation. It goes away
    // when the next message arrives or after a short time.
    const [live, setLive] = useState<{text: string, conv: string, seen: number} | null>(null)

    useEffect(() => EventsOn('view:' + session.id, (v: View) => {
        setViews(prev => ({...prev, [v.conversationId]: v}))
    }), [session.id])

    useEffect(() => EventsOn('progress:' + session.id, (p: Progress) => {
        setLive({text: p.text, conv: p.conversationId, seen: -1})
    }), [session.id])
    const view = conv ? views[conv] : undefined
    const messageCount = view?.messages.length ?? 0
    useEffect(() => {
        if (!live) return
        if (live.seen < 0) { setLive({...live, seen: messageCount}); return }
        if (messageCount > live.seen) setLive(null)
    }, [messageCount, live])
    useEffect(() => {
        if (!live) return
        const t = setTimeout(() => setLive(null), 20000)
        return () => clearTimeout(t)
    }, [live?.text])
    useEffect(() => { if (view) onCursor(session.id, view.conversationId, view.cursor) }, [view?.cursor, view?.conversationId])
    useEffect(() => {
        if (forcedConv) void open(forcedConv)
    }, [forcedConv])
    useEffect(() => { chatEnd.current?.scrollIntoView({block: 'end'}) }, [view?.messages.length])

    const run = async (fn: () => Promise<unknown>) => {
        setError('')
        try { await fn() } catch (e) { setError(String(e)) }
    }

    const create = () => run(async () => setConv(await CreateConversation(session.id, agent, 'console')))
    const open = (id: string) => run(async () => {
        setConv(id)
        if (id && !views[id]) await Subscribe(session.id, id)
    })
    const send = () => run(async () => {
        if (!conv || !text.trim()) return
        const r = await Send(session.id, conv, text)
        setLast(r.disposition + (r.error ? ' · ' + r.error.code : ''))
        if (r.disposition === 'ACCEPTED') setText('')
    })

    const anchored = new Set(view?.messages.map(m => m.eventId) ?? [])
    const renderSurface = (s: Surface) => renderUi && view
        ? <A2uiSurface key={s.id + ':' + s.revision} messages={s.messages}
                       onAction={async (name, ctx) => {
                           // A widget's button sends its action id; the press names the widget and the revision shown (ADR 0054).
                           const sent = name === 'robotelos.surface_action' ? {...ctx, surface_id: s.id, revision: s.revision} : ctx
                           const r = await SurfaceAction(session.id, view.conversationId, name, sent)
                           return r.disposition + (r.error ? ' · ' + r.error.code : '')
                       }}/>
        : <div key={s.id} className="a2-fallback">{s.fallback}</div>

    const known = Array.from(new Set([...conversations, ...Object.keys(views)]))

    return (
        <div className={'client' + (visible ? ' visible' : '')} data-testid={'client-' + session.transport}>
            <div className="client-head">
                <span className="who">{session.name}</span>
                <span className="badge transport">{session.transport.toUpperCase()}</span>
                <span className="badge">{session.principal}</span>
                <select value={conv} onChange={e => void open(e.target.value)}>
                    <option value="">open conversation…</option>
                    {known.map(c => <option key={c} value={c}>{c}</option>)}
                </select>
                <select value={agent} onChange={e => setAgent(e.target.value)}>
                    <option value="mock">mock agent</option>
                    <option value="flaky">flaky agent (fails on "boom")</option>
                </select>
                <button onClick={() => void create()}>New conversation</button>
                <div className="spacer"/>
                <label title="Off: show the plain-text fallback instead of the A2UI surface">
                    <input type="checkbox" checked={renderUi} onChange={e => setRenderUi(e.target.checked)}/> render A2UI
                </label>
                <button title="Drop the connection, reconnect and resume from the last cursor"
                        onClick={() => void run(() => Reconnect(session.id))}>Reconnect</button>
                {view && <span className={'badge ' + (view.status === 'live' ? (view.upToDate ? 'ok' : '') : 'bad')}>{view.status === 'live' && !view.upToDate ? 'catching up' : view.status} · seq {view.cursor}</span>}
            </div>

            {error && <div className="notice bad">{error}</div>}
            {view && view.status !== 'live' && <div className="notice bad">{view.status}: {view.error}</div>}
            {view && (
                <details className="client-meta">
                    <summary>
                        Sync · {view.status} · seq {view.cursor}
                        {view.upToDate === false ? ' · catching up' : ''}
                    </summary>
                    <p className="small muted">
                        Participants: {view.participants.map(p => `${p.display || p.id} (${p.kind}, ${p.role})`).join(', ')}
                    </p>
                </details>
            )}

            <div className="chat">
                {!view && <div className="empty">Create a conversation, or open one made in another tab.</div>}
                {view?.messages.map(m => (
                    <Fragment key={m.eventId}>
                        <div className={'msg' + (m.mine ? ' mine' : '') + (m.type === 'robotelos.outcome' ? ' outcome' : '')}>
                            <div className="meta">{m.senderName} · {new Date(m.createdAt).toLocaleTimeString()}</div>
                            {m.text}
                        </div>
                        {view.surfaces.filter(sf => sf.anchorEventId === m.eventId).map(renderSurface)}
                    </Fragment>
                ))}
                {live && live.conv === conv && <div className="msg progress" data-testid="progress-line">{live.text}<span className="dots"/></div>}
                <div ref={chatEnd}/>
            </div>

            {view && view.surfaces.some(sf => !anchored.has(sf.anchorEventId ?? '')) && (
                <div className="surfaces">{view.surfaces.filter(sf => !anchored.has(sf.anchorEventId ?? '')).map(renderSurface)}</div>
            )}

            <div className="composer">
                <input value={text} placeholder={conv ? 'Message  (try: run ls -la)' : 'Open a conversation first'} disabled={!conv}
                       onChange={e => setText(e.target.value)} onKeyDown={e => { if (e.key === 'Enter') void send() }}/>
                <button className="primary" disabled={!conv} onClick={() => void send()}>Send</button>
                <button disabled={!conv} title="Sends 'run date': the mock agent asks for approval"
                        onClick={() => void run(async () => { await Send(session.id, conv, 'run date') })}>Ask for approval</button>
                {last && <span className="badge">{last}</span>}
            </div>

            {view && (
                <details className="log">
                    <summary>Protocol log ({view.events.length} events)</summary>
                    {view.events.map((e, i) => <pre key={i}>{e}</pre>)}
                </details>
            )}
        </div>
    )
}
