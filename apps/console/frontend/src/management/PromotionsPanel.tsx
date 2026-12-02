import {useCallback, useEffect, useState} from 'react'
import {ControlDecidePromotion, ControlPromotions} from '../../wailsjs/go/main/Control'
import type {main} from '../../wailsjs/go/models'
import {awaitsDecision} from './status'

type Props = {names: Record<string, string>; tick: number; onChanged: () => void; onError: (e: string) => void}

// Promotions across environments. Approved is not done: a promotion succeeds when the fleets
// report the release Ready, so the state shown is the control plane's, not the click's.
export function PromotionsPanel({names, tick, onChanged, onError}: Props) {
    const [list, setList] = useState<main.PromotionDTO[]>([])
    const [busy, setBusy] = useState('')
    const load = useCallback(() => ControlPromotions('').then(setList).catch(e => onError(String(e))), [onError])
    useEffect(() => { void load() }, [load, tick])

    const decide = async (id: string, approve: boolean) => {
        setBusy(id)
        try { await ControlDecidePromotion(id, approve, ''); onChanged(); await load() } catch (e) { onError(String(e).replace(/^Error: /, '')) } finally { setBusy('') }
    }
    if (list.length === 0) return <div className="empty-note">No promotions.</div>
    return (
        <table className="grid">
            <thead><tr><th>Agent</th><th>Version</th><th>From → to</th><th>State</th><th></th></tr></thead>
            <tbody>
                {list.map(p => (
                    <tr key={p.id}>
                        <td>{names[p.agentId] ?? p.agentId}</td>
                        <td>v{p.version}</td>
                        <td>{p.from} → {p.to}</td>
                        <td><span className={'chip ' + (p.state === 'failed' || p.state === 'rejected' ? 'bad' : awaitsDecision(p.state) ? 'warn' : '')}>{p.state.replace('_', ' ')}</span>
                            {p.failureReason && <div className="muted small">{p.failureReason}</div>}</td>
                        <td>{awaitsDecision(p.state) && (
                            <>
                                <button className="primary" disabled={busy === p.id} onClick={() => void decide(p.id, true)}>Approve</button>{' '}
                                <button disabled={busy === p.id} onClick={() => void decide(p.id, false)}>Reject</button>
                            </>
                        )}</td>
                    </tr>
                ))}
            </tbody>
        </table>
    )
}
