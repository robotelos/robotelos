import {useEffect, useState} from 'react'
import {ControlFleets} from '../../wailsjs/go/main/Control'
import type {main} from '../../wailsjs/go/models'

type Props = {tick: number; onError: (e: string) => void}

// Fleets and their shared runtime pools: what is desired and what each fleet has caught up with.
export function FleetsPanel({tick, onError}: Props) {
    const [data, setData] = useState<main.FleetOverviewDTO | null>(null)
    useEffect(() => { ControlFleets().then(setData).catch(e => onError(String(e))) }, [tick, onError])
    if (!data) return <div className="empty-note">Loading…</div>
    if (!data.allowed) return <div className="empty-note">{data.reason}</div>
    if (data.fleets.length === 0) return <div className="empty-note">No fleets are registered.</div>
    return (
        <>
            <p className="muted">{data.counts.fleets} fleets · {data.counts.pools} pools · {data.counts.poolsOutOfSync} not at the desired generation</p>
            <table className="grid">
                <thead><tr><th>Fleet</th><th>Class</th><th>Pool</th><th>Generation</th><th>Replicas</th><th>State</th></tr></thead>
                <tbody>
                    {data.fleets.flatMap(f => f.pools.length === 0
                        ? [<tr key={f.id}><td><b>{f.name}</b></td><td>{f.class}</td><td className="muted" colSpan={4}>no pools</td></tr>]
                        : f.pools.map((p, i) => (
                            <tr key={f.id + p.name}>
                                <td>{i === 0 && <b>{f.name}</b>}</td><td>{i === 0 && f.class}</td>
                                <td>{p.name}</td>
                                <td>desired {p.generation} · seen {p.observedGeneration}</td>
                                <td>{p.readyReplicas} ready of {p.replicasMin}–{p.replicasMax}</td>
                                <td>{p.inSync ? <span className="tone-ok">✔ in sync</span> : <span className="tone-warn">↻ catching up</span>}</td>
                            </tr>
                        )))}
                </tbody>
            </table>
        </>
    )
}
