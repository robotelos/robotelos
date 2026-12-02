import type {main} from '../../wailsjs/go/models'
import {Badge} from './Badge'
import {cellTitle, type Row} from './status'

type Props = {overview: main.OverviewDTO; rows: Row[]; selected: string; onSelect: (agentId: string) => void}

// One line per agent, one column per environment: the version, the sync and health of what runs
// there, and one dot per fleet (filled when that fleet runs exactly what is desired).
export function OverviewTable({overview, rows, selected, onSelect}: Props) {
    const byId = new Map(overview.agents.map(a => [a.agentId, a]))
    if (rows.length === 0) return <div className="empty-note">No agent matches.</div>
    return (
        <table className="grid">
            <thead>
                <tr>
                    <th>Agent</th>
                    <th title="The newest published version">Latest</th>
                    {overview.environments.map(e => (
                        <th key={e.name} className={e.enabled ? '' : 'off'} title={e.enabled ? e.label : 'This environment is turned off'}>
                            {e.name}{e.enabled ? '' : ' (off)'}
                        </th>
                    ))}
                </tr>
            </thead>
            <tbody>
                {rows.map(r => {
                    const full = byId.get(r.agentId)!
                    return (
                        <tr key={r.agentId} className={r.agentId === selected ? 'selected' : ''} onClick={() => onSelect(r.agentId)}>
                            <td className="name"><b>{full.name}</b>{r.outOfDate && <span className="chip warn" title="A newer version exists than one deployed, or a fleet lags">behind</span>}
                                <div className="muted small">{full.description}</div></td>
                            <td>v{full.latestVersion || '–'}</td>
                            {full.cells.map(c => (
                                <td key={c.environment} className={'cell' + (c.enabled || c.deployed ? '' : ' off')} title={cellTitle(c)}>
                                    {c.deployed ? (
                                        <>
                                            <div className="version">v{c.version}{c.version < full.latestVersion && <span className="chip warn" title={`v${full.latestVersion} is available`}>↑</span>}</div>
                                            <div><Badge value={c.sync}/></div>
                                            <div><Badge value={c.health}/></div>
                                            <div className="dots">{c.fleets.map(f => (
                                                <span key={f.fleetId} className={'dot ' + (f.inSync ? 'in' : 'out')} title={`${f.fleetId}: generation ${f.generation}, ${f.phase}${f.inSync ? '' : ' (not the desired release)'}`}/>
                                            ))}</div>
                                        </>
                                    ) : <span className="muted">–</span>}
                                </td>
                            ))}
                        </tr>
                    )
                })}
            </tbody>
        </table>
    )
}
