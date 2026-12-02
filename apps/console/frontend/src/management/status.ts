// What the management view decides about the data it is given, as pure functions so that
// they are tested without a browser: which rows a filter shows, how a status is toned,
// what the next environment of a promotion is, and how old a reading is.

export type Cell = {
    environment: string; enabled: boolean; deployed: boolean; revoked: boolean; version: number
    generation: number; sync: string; health: string; reason: string
}
export type Row = {agentId: string; name: string; latestVersion: number; outOfDate: boolean; cells: Cell[]}
export type Env = {name: string; enabled: boolean}

export type Filter = 'all' | 'attention' | 'out-of-sync' | 'degraded' | 'not-deployed'

export const filters: {id: Filter; label: string; hint: string}[] = [
    {id: 'all', label: 'All', hint: 'Every agent'},
    {id: 'attention', label: 'Needs attention', hint: 'Not synced, not healthy, or behind its latest version'},
    {id: 'out-of-sync', label: 'Not up to date', hint: 'A fleet does not run what is desired yet, or none has reported'},
    {id: 'degraded', label: 'Degraded', hint: 'A fleet reports a failure'},
    {id: 'not-deployed', label: 'Not deployed', hint: 'Published but running nowhere'},
]

const deployed = (r: Row) => r.cells.filter(c => c.deployed && !c.revoked)

export function matches(row: Row, filter: Filter, query: string): boolean {
    if (query && !row.name.toLowerCase().includes(query.trim().toLowerCase())) return false
    const live = deployed(row)
    switch (filter) {
        case 'all': return true
        case 'attention': return row.outOfDate || live.some(c => c.sync !== 'Synced' || c.health !== 'Healthy')
        case 'out-of-sync': return live.some(c => c.sync === 'OutOfSync' || c.sync === 'Unknown')
        case 'degraded': return live.some(c => c.health === 'Degraded')
        case 'not-deployed': return live.length === 0
    }
}

export type Tone = 'ok' | 'warn' | 'bad' | 'info' | 'muted'

export function tone(value: string): Tone {
    switch (value) {
        case 'Synced': case 'Healthy': return 'ok'
        case 'OutOfSync': return 'warn'
        case 'Degraded': return 'bad'
        case 'Progressing': return 'info'
        default: return 'muted' // Unknown, Missing, NotDeployed and anything new
    }
}

// The icon next to a status, so that colour is never the only signal.
export function glyph(value: string): string {
    switch (value) {
        case 'Synced': return '✔'
        case 'OutOfSync': return '↻'
        case 'Healthy': return '♥'
        case 'Degraded': return '✖'
        case 'Progressing': return '…'
        case 'Missing': case 'NotDeployed': return '–'
        default: return '?'
    }
}

// nextEnvironment is where a promotion from env goes: the next enabled environment in order.
export function nextEnvironment(envs: Env[], from: string): string {
    const i = envs.findIndex(e => e.name === from)
    if (i < 0) return ''
    return envs.slice(i + 1).find(e => e.enabled)?.name ?? ''
}

// ago describes how old a reading is, so that a stale dashboard is never mistaken for a live one.
export function ago(iso: string, now: number): string {
    const t = Date.parse(iso)
    if (!iso || Number.isNaN(t)) return 'never'
    const s = Math.max(0, Math.round((now - t) / 1000))
    if (s < 5) return 'just now'
    if (s < 60) return `${s} s ago`
    if (s < 3600) return `${Math.floor(s / 60)} min ago`
    return `${Math.floor(s / 3600)} h ago`
}

export function shortDigest(d: string): string {
    return d ? d.replace(/^sha256:/, '').slice(0, 10) : ''
}

// cellTitle is the tooltip of a cell: the facts behind its badges.
export function cellTitle(c: Cell): string {
    if (!c.deployed) return `Nothing is deployed to ${c.environment}`
    const parts = [`${c.environment}: v${c.version}, generation ${c.generation}`, `${c.sync} · ${c.health}`]
    if (c.reason) parts.push(c.reason)
    return parts.join('\n')
}

// A promotion waits for a person when it needs approval and has not been decided.
export const awaitsDecision = (state: string) => state === 'awaiting_approval' || state === 'requested'
