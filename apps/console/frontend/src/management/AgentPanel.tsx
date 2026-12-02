import {useCallback, useEffect, useState} from 'react'
import {ControlAgent, ControlDeploy, ControlPublish, ControlRequestPromotion, ControlRollback} from '../../wailsjs/go/main/Control'
import type {main} from '../../wailsjs/go/models'
import {Badge} from './Badge'
import {nextEnvironment, shortDigest} from './status'

type Props = {row: main.RowDTO; environments: main.EnvironmentDTO[]; onChanged: () => void; onClose: () => void; onError: (e: string) => void}

// The detail of one agent: what runs in each environment and which fleets have caught up, the
// versions to deploy, and the deployment history. Every change passes the generation the user
// saw, so a change made by someone else meanwhile is refused and not overwritten.
export function AgentPanel({row, environments, onChanged, onClose, onError}: Props) {
    const [detail, setDetail] = useState<main.AgentDetailDTO | null>(null)
    const [busy, setBusy] = useState(false)
    const [pick, setPick] = useState<Record<string, number>>({})

    const load = useCallback(() => ControlAgent(row.agentId).then(setDetail).catch(e => onError(String(e))), [row.agentId, onError])
    useEffect(() => { void load() }, [load, row.cells.map(c => c.generation).join(',')])

    const act = async (what: () => Promise<unknown>) => {
        setBusy(true)
        try { await what(); onChanged(); await load() } catch (e) { onError(String(e).replace(/^Error: /, '')) } finally { setBusy(false) }
    }

    return (
        <aside className="panel" aria-label={'Agent ' + row.name}>
            <div className="panel-head">
                <h3>{row.name}</h3>
                <button onClick={onClose} title="Close">×</button>
            </div>
            <p className="muted small">{row.description || 'No description'}</p>

            {detail?.draftChanged && (
                <div className="notice">
                    The draft has changes no version has taken.{' '}
                    <button disabled={busy} onClick={() => void act(() => ControlPublish(row.agentId))}>Publish a new version</button>
                </div>
            )}

            <h4>Environments</h4>
            {row.cells.map(c => {
                const next = nextEnvironment(environments, c.environment)
                const choice = pick[c.environment] ?? detail?.versions[0]?.number ?? 0
                return (
                    <section key={c.environment} className="env">
                        <div className="env-head">
                            <b>{c.environment}</b>
                            {c.deployed ? <><span>v{c.version} · generation {c.generation}</span><Badge value={c.sync}/><Badge value={c.health}/></> : <span className="muted">not deployed</span>}
                        </div>
                        {c.reason && <div className="muted small">{c.reason}</div>}
                        {c.fleets.length > 0 && (
                            <table className="mini">
                                <thead><tr><th>Fleet</th><th>Runs</th><th>Phase</th><th></th></tr></thead>
                                <tbody>{c.fleets.map(f => (
                                    <tr key={f.fleetId}>
                                        <td title={f.fleetId}>{f.fleetId.slice(0, 8)}</td>
                                        <td>generation {f.generation} <span className="muted">{shortDigest(f.digest)}</span></td>
                                        <td>{f.phase}</td>
                                        <td>{f.inSync ? <span className="tone-ok">✔ in sync</span> : <span className="tone-warn">↻ behind</span>}</td>
                                    </tr>
                                ))}</tbody>
                            </table>
                        )}
                        {c.enabled && (
                            <div className="env-actions">
                                <select aria-label={'Version for ' + c.environment} value={choice} onChange={e => setPick({...pick, [c.environment]: Number(e.target.value)})}>
                                    {(detail?.versions ?? []).map(v => <option key={v.number} value={v.number}>v{v.number}</option>)}
                                </select>
                                <button className="primary" disabled={busy || !choice || (c.deployed && choice === c.version)}
                                        onClick={() => void act(() => ControlDeploy(row.agentId, c.environment, choice, c.generation))}>
                                    Deploy
                                </button>
                                <button disabled={busy || !c.deployed} onClick={() => void act(() => ControlRollback(row.agentId, c.environment, c.generation))}>Roll back</button>
                                {next && c.deployed && (
                                    <button disabled={busy} title={`Ask to promote v${c.version} to ${next}`}
                                            onClick={() => void act(() => ControlRequestPromotion(row.agentId, c.version, c.environment, next))}>
                                        Promote to {next}
                                    </button>
                                )}
                            </div>
                        )}
                    </section>
                )
            })}

            <h4>Versions</h4>
            <ul className="plain">
                {(detail?.versions ?? []).map(v => <li key={v.number}>v{v.number} <span className="muted">{v.status} · {shortDigest(v.digest)}</span></li>)}
            </ul>

            <h4>Deployment history</h4>
            <ul className="plain">
                {(detail?.deployments ?? []).map(d => (
                    <li key={d.id}>{d.environment} · {d.kind} v{d.version} <span className="muted">generation {d.generation} · {d.status}</span></li>
                ))}
                {detail && detail.deployments.length === 0 && <li className="muted">Nothing deployed yet.</li>}
            </ul>
        </aside>
    )
}
