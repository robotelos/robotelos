import {useCallback, useEffect, useMemo, useState} from 'react'
import {Connect, Conversations, CreateConversation, Disconnect, Server, VoiceStart, VoiceStop} from '../wailsjs/go/main/Hub'
import {main} from '../wailsjs/go/models'
import {EventsOn} from '../wailsjs/runtime/runtime'
import {ClientTab} from './ClientTab'
import {VoicePane} from './VoicePane'

type Transport = 'ws' | 'grpc' | 'sse'

export default function ProtocolConsole() {
    const [server, setServer] = useState<main.ServerInfo | null>(null)
    const [tabs, setTabs] = useState<main.SessionInfo[]>([])
    const [active, setActive] = useState<string>('')
    const [split, setSplit] = useState(false)
    const [conversations, setConversations] = useState<string[]>([])
    const [error, setError] = useState('')
    const [user, setUser] = useState('')
    const [transport, setTransport] = useState<Transport>('ws')
    const [url, setUrl] = useState('')
    const [forced, setForced] = useState('')
    const [voices, setVoices] = useState<{info: main.VoiceInfo; title: string}[]>([])
    const [language, setLanguage] = useState('de')
    const [cursors, setCursors] = useState<Record<string, {conv: string; seq: number}>>({})
    const onCursor = useCallback((id: string, conv: string, seq: number) =>
        setCursors(prev => ({...prev, [id]: {conv, seq}})), [])

    useEffect(() => {
        Server().then(s => { setServer(s); setUser(u => u || (s.users?.[0]?.token ?? '')) })
        Conversations().then(setConversations)
        return EventsOn('conversations', (list: string[]) => setConversations(list))
    }, [])

    const defaultUrl = useCallback((t: Transport): string => {
        if (!server) return ''
        return t === 'ws' ? server.webSocketUrl : t === 'grpc' ? server.grpcAddr : server.sseUrl
    }, [server])

    const tokenOf = useCallback((name: string): string => server?.users?.find(u => u.name === name)?.token ?? '', [server])

    const connect = useCallback(async (token: string, t: Transport, address: string): Promise<main.SessionInfo | null> => {
        setError('')
        const name = (server?.users.find(u => u.token === token)?.name ?? token) + ' · ' + t
        try {
            const info = await Connect({name, transport: t, url: address || defaultUrl(t), token})
            setTabs(prev => [...prev, info])
            setActive(info.id)
            return info
        } catch (e) {
            setError(String(e))
            return null
        }
    }, [server, defaultUrl])

    // Alice on two devices that speak different transports, in one shared conversation.
    const demo = useCallback(async () => {
        const a = await connect(tokenOf('Alice'), 'ws', '')
        const b = await connect(tokenOf('Alice'), 'grpc', '')
        if (!a || !b) return
        setSplit(true)
        try {
            setForced(await CreateConversation(a.id, 'mock', 'demo'))
        } catch (e) {
            setError(String(e))
        }
    }, [connect, tokenOf])

    // A call joins a conversation as the person of a client: the same person can then read it as
    // text in another client, over another transport.
    const startVoice = useCallback(async (sessionId: string, conv: string, title: string) => {
        try {
            const info = await VoiceStart(sessionId, conv, language)
            setVoices(prev => [...prev, {info, title}])
            setSplit(true)
        } catch (e) {
            setError(String(e))
        }
    }, [language])

    const hangUp = useCallback(async (id: string) => {
        await VoiceStop(id).catch(() => undefined)
        setVoices(prev => prev.filter(v => v.info.id !== id))
    }, [])

    // Alice speaks in a call (WebRTC) and reads the same conversation as text on another device.
    const voiceDemo = useCallback(async () => {
        const a = await connect(tokenOf('Alice'), 'ws', '')
        const b = await connect(tokenOf('Alice'), 'grpc', '')
        if (!a || !b) return
        setSplit(true)
        try {
            const conv = await CreateConversation(a.id, 'mock', 'voice demo')
            setForced(conv)
            await startVoice(a.id, conv, 'Call · Alice')
        } catch (e) {
            setError(String(e))
        }
    }, [connect, startVoice, tokenOf])

    const sync = useMemo(() => {
        const byConv: Record<string, {name: string; seq: number}[]> = {}
        tabs.forEach(t => {
            const c = cursors[t.id]
            if (c) (byConv[c.conv] ??= []).push({name: t.name, seq: c.seq})
        })
        const shared = Object.values(byConv).find(l => l.length > 1)
        if (!shared) return null
        return {list: shared, inSync: shared.every(x => x.seq === shared[0].seq)}
    }, [tabs, cursors])

    const close = useCallback(async (id: string) => {
        await Disconnect(id).catch(() => undefined)
        setTabs(prev => {
            const rest = prev.filter(t => t.id !== id)
            setActive(a => (a === id ? (rest[0]?.id ?? '') : a))
            return rest
        })
    }, [])

    const users = server?.users ?? []

    return (
        <div className="app">
            <div className="topbar">
                {tabs.map(t => (
                    <div key={t.id} className={'tab' + (t.id === active ? ' active' : '')} onClick={() => setActive(t.id)}>
                        {t.name}{' '}
                        <span title="Close this client" onClick={e => { e.stopPropagation(); void close(t.id) }}>×</span>
                    </div>
                ))}
                <div className="spacer"/>
                <label>
                    <input type="checkbox" checked={split} onChange={e => setSplit(e.target.checked)}/> side by side
                </label>
            </div>

            {sync && (
                <div className={'notice ' + (sync.inSync ? 'ok' : '')}>
                    {sync.inSync ? '✔ in sync' : '… catching up'}: {sync.list.map(x => `${x.name} at seq ${x.seq}`).join('  ·  ')}
                </div>
            )}

            <div className="form">
                <strong>New client</strong>
                <select value={user} onChange={e => setUser(e.target.value)}>
                    {users.map(u => <option key={u.token} value={u.token}>{u.name}</option>)}
                </select>
                <select value={transport} onChange={e => setTransport(e.target.value as Transport)}>
                    <option value="ws">WebSocket</option>
                    <option value="grpc">gRPC</option>
                    <option value="sse">HTTP + SSE</option>
                </select>
                <input className="url" placeholder={defaultUrl(transport) || 'server address'} value={url}
                       onChange={e => setUrl(e.target.value)}/>
                <button className="primary" disabled={!server || !!server.error} onClick={() => void connect(user, transport, url)}>Connect</button>
                <button disabled={!server || !!server.error} onClick={() => void demo()}
                        title="Opens Alice on WebSocket and Alice on gRPC side by side in one conversation">
                    Demo: Alice on two devices
                </button>
                <select value={language} onChange={e => setLanguage(e.target.value)} title="Language of the call">
                    <option value="de">German</option>
                    <option value="en">English</option>
                </select>
                <button disabled={!server || !!server.error} onClick={() => void voiceDemo()}
                        title="Alice in a call (WebRTC, left) and as a text client over gRPC (right), in one conversation. Needs the voice gateway.">
                    Demo: voice call + text
                </button>
                <button disabled={!tabs.find(t => t.id === active) || !cursors[active]}
                        onClick={() => { const t = tabs.find(x => x.id === active); if (t) void startVoice(t.id, cursors[active].conv, `Call · ${t.name}`) }}
                        title="Starts a call in the conversation open in the active client">
                    Voice call
                </button>
                {error && <span className="badge bad">{error}</span>}
            </div>

            <div className="workspace">
                {tabs.length === 0 && (
                    <div className="empty">
                        <h3>Robotelos protocol console</h3>
                        <p>Every tab is an independent client with its own connection. {server?.mode === 'embedded' ? 'An embedded server with a mock agent is running' : 'The local stack of robotelos dev up (the real gateway on PostgreSQL)'}
                            {server ? ` (ws ${server.webSocketUrl}, grpc ${server.grpcAddr})` : ''}.</p>
                        {server?.error && <p className="badge bad">{server.error}</p>}
                        <p>Try: connect Alice twice (WebSocket and gRPC), create a conversation in one tab and open it in the other.</p>
                        <div className="row">
                            <button disabled={!server || !!server.error} onClick={() => void connect(tokenOf('Alice'), 'ws', '')}>Alice · WebSocket</button>
                            <button disabled={!server || !!server.error} onClick={() => void connect(tokenOf('Alice'), 'grpc', '')}>Alice · gRPC</button>
                            <button disabled={!server || !!server.error} onClick={() => void connect(tokenOf('Bob'), 'ws', '')}>Bob · WebSocket</button>
                        </div>
                    </div>
                )}
                {voices.map(v => <VoicePane key={v.info.id} info={v.info} title={v.title} onClose={() => void hangUp(v.info.id)}/>)}
                {tabs.map(t => (
                    <ClientTab key={t.id} session={t} visible={split || t.id === active} conversations={conversations}
                               forcedConv={forced} onCursor={onCursor}/>
                ))}
            </div>
        </div>
    )
}
