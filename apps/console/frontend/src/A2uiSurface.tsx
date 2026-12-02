import {ReactNode, useMemo, useState} from 'react'

// A minimal A2UI v1.0 renderer for the basic catalog subset used by Robotelos
// approvals: Card, Column, Row, Text and Button, with "@path" bindings.
// Anything else renders as a visible placeholder. It never executes code and
// only produces an action intent; the host decides what an action means.

type Comp = Record<string, any>
type Model = Record<string, any>

export type ActionHandler = (name: string, context: Record<string, unknown>) => Promise<string | void>

function pointerSet(model: Model, path: string, value: unknown): Model {
    if (path === '' || path === '/') return (value ?? {}) as Model
    const keys = path.split('/').slice(1).map(k => k.replace(/~1/g, '/').replace(/~0/g, '~'))
    const root: Model = {...model}
    let cur: Record<string, any> = root
    keys.slice(0, -1).forEach(k => {
        cur[k] = {...(cur[k] ?? {})}
        cur = cur[k]
    })
    const last = keys[keys.length - 1]
    if (value === null) delete cur[last]
    else cur[last] = value
    return root
}

function pointerGet(model: Model, path: string): unknown {
    let cur: any = model
    for (const k of path.split('/').slice(1)) {
        if (cur == null) return undefined
        cur = cur[k.replace(/~1/g, '/').replace(/~0/g, '~')]
    }
    return cur
}

function build(messages: any[]): {comps: Record<string, Comp>; model: Model} {
    const comps: Record<string, Comp> = {}
    let model: Model = {}
    const addComps = (list?: Comp[]) => list?.forEach(c => { comps[c.id] = c })
    for (const m of messages) {
        if (m.createSurface) {
            addComps(m.createSurface.components)
            if (m.createSurface.dataModel) model = m.createSurface.dataModel
        }
        if (m.updateComponents) addComps(m.updateComponents.components)
        if (m.updateDataModel) model = pointerSet(model, m.updateDataModel.path ?? '/', m.updateDataModel.value)
    }
    return {comps, model}
}

export function A2uiSurface({messages, onAction}: {messages: any[]; onAction: ActionHandler}) {
    const {comps, model} = useMemo(() => build(messages), [messages])
    const [busy, setBusy] = useState(false)
    const [result, setResult] = useState('')

    const resolve = (v: any): any =>
        v && typeof v === 'object' && '@path' in v ? pointerGet(model, v['@path']) : v

    const render = (id: string): ReactNode => {
        const c = comps[id]
        if (!c) return null
        switch (c.component) {
            case 'Card':
                return <div className="a2-card" key={id}>{render(c.child)}</div>
            case 'Column':
                return <div className="a2-col" key={id}>{(c.children ?? []).map(render)}</div>
            case 'Row':
                return <div className="a2-row" key={id}>{(c.children ?? []).map(render)}</div>
            case 'Text':
                return <div className={'a2-text ' + (c.variant ?? 'body')} key={id}>{String(resolve(c.text) ?? '')}</div>
            case 'Button': {
                const ev = c.action?.event
                const click = async () => {
                    if (!ev) return
                    const ctx = Object.fromEntries(Object.entries(ev.context ?? {}).map(([k, v]) => [k, resolve(v)]))
                    setBusy(true)
                    try {
                        setResult((await onAction(ev.name, ctx)) ?? '')
                    } catch (e) {
                        setResult(String(e))
                    } finally {
                        setBusy(false)
                    }
                }
                return (
                    <button key={id} className={c.variant === 'primary' ? 'primary' : ''} disabled={busy || !ev}
                            onClick={() => void click()}>
                        {render(c.child)}
                    </button>
                )
            }
            default:
                return <div key={id} className="a2-unsupported">[unsupported component: {String(c.component)}]</div>
        }
    }

    return (
        <div className="a2-surface">
            {render('root')}
            {result && <div className="a2-result">{result}</div>}
        </div>
    )
}
