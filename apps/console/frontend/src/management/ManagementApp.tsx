import {useCallback, useEffect, useMemo, useRef, useState} from 'react'
import {ControlConnect, ControlDisconnect, ControlOverview} from '../../wailsjs/go/main/Control'
import type {main} from '../../wailsjs/go/models'
import {AgentPanel} from './AgentPanel'
import {FleetsPanel} from './FleetsPanel'
import {OverviewTable} from './OverviewTable'
import {PromotionsPanel} from './PromotionsPanel'
import {Summary} from './Summary'
import {ago, filters, matches, type Filter} from './status'

const refreshMs = 3000

// Remembers the address and account, never the token.
const remembered = (key: string, fallback: string): string => {
    try { return window.localStorage.getItem('robotelos.mgmt.' + key) ?? fallback } catch { return fallback }
}
const remember = (key: string, value: string) => {
    try { window.localStorage.setItem('robotelos.mgmt.' + key, value) } catch { /* private window: nothing to remember */ }
}

type Section = 'agents' | 'promotions' | 'fleets'

export default function ManagementApp() {
    const [address, setAddress] = useState(remembered('address', '127.0.0.1:18080'))
    const [account, setAccount] = useState(remembered('account', ''))
    const [token, setToken] = useState('')
    const [info, setInfo] = useState<main.ControlInfo | null>(null)
    const [overview, setOverview] = useState<main.OverviewDTO | null>(null)
    const [error, setError] = useState('')         // a failed action: stays until dismissed
    const [liveError, setLiveError] = useState('')   // a failed refresh: goes away when one succeeds
    const [refreshing, setRefreshing] = useState(false)
    const [paused, setPaused] = useState(false)
    const [filter, setFilter] = useState<Filter>('all')
    const [query, setQuery] = useState('')
    const [section, setSection] = useState<Section>('agents')
    const [selected, setSelected] = useState('')
    const [now, setNow] = useState(Date.now())
    const [tick, setTick] = useState(0)
    const inflight = useRef(false)

    const refresh = useCallback(async () => {
        if (inflight.current) return
        inflight.current = true
        setRefreshing(true)
        try {
            setOverview(await ControlOverview())
            setLiveError('')
            setTick(t => t + 1)
        } catch (e) {
            setLiveError(String(e).replace(/^Error: /, ''))
        } finally {
            inflight.current = false
            setRefreshing(false)
        }
    }, [])

    useEffect(() => {
        if (!info?.accountId) return // a platform administrator without an account has no overview to refresh
        void refresh()
        if (paused) return
        const id = window.setInterval(() => void refresh(), refreshMs)
        return () => window.clearInterval(id)
    }, [info, paused, refresh])
    useEffect(() => { const id = window.setInterval(() => setNow(Date.now()), 1000); return () => window.clearInterval(id) }, [])

    const connect = async () => {
        setError('')
        try {
            const i = await ControlConnect({address: address.trim(), token: token.trim(), accountId: account.trim(), caFile: ''})
            remember('address', address.trim()); remember('account', account.trim())
            setToken('')
            setSection(i.accountId ? 'agents' : 'fleets')
            setInfo(i)
        } catch (e) {
            setError(String(e).replace(/^Error: /, ''))
        }
    }
    const disconnect = async () => {
        await ControlDisconnect().catch(() => undefined)
        setInfo(null); setOverview(null); setSelected('')
    }

    const rows = useMemo(() => (overview?.agents ?? []).filter(r => matches(r, filter, query)), [overview, filter, query])
    const names = useMemo(() => Object.fromEntries((overview?.agents ?? []).map(a => [a.agentId, a.name])), [overview])
    const selectedRow = overview?.agents.find(a => a.agentId === selected)

    if (!info) {
        return (
            <div className="mgmt">
                <form className="connect" onSubmit={e => { e.preventDefault(); void connect() }}>
                    <h2>Management</h2>
                    <p className="muted">Connect to a control plane to see what is deployed, what is synced, and what is not yet up to date.</p>
                    <label>Platform API address<input aria-label="Platform API address" value={address} onChange={e => setAddress(e.target.value)} placeholder="host:port"/></label>
                    <label>Account id (empty for platform administration)<input aria-label="Account id" value={account} onChange={e => setAccount(e.target.value)}/></label>
                    <label>Access token<input aria-label="Access token" type="password" autoComplete="off" value={token} onChange={e => setToken(e.target.value)}/></label>
                    <p className="muted small">The token is used for this session only. It is kept in memory and is never stored.</p>
                    <button className="primary" type="submit" disabled={!address || !token}>Connect</button>
                    {error && <div className="badge tone-bad" role="alert">{error}</div>}
                </form>
            </div>
        )
    }

    return (
        <div className="mgmt">
            <div className="mgmt-bar">
                <strong>Management</strong>
                <span className="muted small">{info.address} · {info.accountId ? `account ${info.accountId.slice(0, 8)}` : 'platform administration'}</span>
                <div className="seg" role="tablist">
                    {((info.accountId ? ['agents', 'promotions', 'fleets'] : ['fleets']) as Section[]).map(s => (
                        <button key={s} role="tab" aria-selected={section === s} className={section === s ? 'on' : ''} onClick={() => setSection(s)}>
                            {s === 'agents' ? 'Agents' : s === 'promotions' ? 'Promotions' : 'Fleets'}
                        </button>
                    ))}
                </div>
                <div className="spacer"/>
                <button onClick={() => void disconnect()}>Disconnect</button>
            </div>
            {liveError && <div className="notice bad" role="alert">Cannot refresh: {liveError}</div>}
            {error && <div className="notice bad" role="alert">{error} <button className="link" onClick={() => setError('')} aria-label="Dismiss">×</button></div>}

            {overview && (
                <Summary counts={overview.counts} at={overview.at} age={ago(overview.at, now)} refreshing={refreshing} paused={paused}
                         onPause={setPaused} onRefresh={() => void refresh()}/>
            )}

            <div className="mgmt-body">
                <div className="mgmt-main">
                    {section === 'agents' && overview && (
                        <>
                            <div className="filters">
                                {filters.map(f => (
                                    <button key={f.id} className={filter === f.id ? 'on' : ''} title={f.hint} onClick={() => setFilter(f.id)}>{f.label}</button>
                                ))}
                                <input className="search" placeholder="Search agents" aria-label="Search agents" value={query} onChange={e => setQuery(e.target.value)}/>
                            </div>
                            <OverviewTable overview={overview} rows={rows} selected={selected} onSelect={id => setSelected(id === selected ? '' : id)}/>
                        </>
                    )}
                    {section === 'promotions' && <PromotionsPanel names={names} tick={tick} onChanged={() => void refresh()} onError={setError}/>}
                    {section === 'fleets' && <FleetsPanel tick={tick} onError={setError}/>}
                </div>
                {section === 'agents' && selectedRow && overview && (
                    <AgentPanel row={selectedRow} environments={overview.environments} onChanged={() => void refresh()} onClose={() => setSelected('')} onError={setError}/>
                )}
            </div>
        </div>
    )
}
