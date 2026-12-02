import type {main} from '../../wailsjs/go/models'

type Props = {counts: main.CountsDTO; at: string; age: string; refreshing: boolean; paused: boolean; onPause: (v: boolean) => void; onRefresh: () => void}

// The counts at the top, like Argo CD's summary of applications: sync on one side, health on the other.
export function Summary({counts, age, refreshing, paused, onPause, onRefresh}: Props) {
    const tile = (label: string, n: number, cls: string, hint: string) => (
        <div className={'tile ' + cls} title={hint}><b>{n}</b><span>{label}</span></div>
    )
    return (
        <div className="summary">
            <div className="tiles" aria-label="Sync">
                <div className="tiles-title">Sync</div>
                {tile('Synced', counts.synced, 'tone-ok', 'Every fleet that reported runs the desired release')}
                {tile('Out of sync', counts.outOfSync, 'tone-warn', 'A fleet runs another generation or digest than desired')}
                {tile('Unknown', counts.unknown, 'tone-muted', 'Deployed, but no fleet has reported yet')}
                {tile('Not deployed', counts.notDeployed, 'tone-muted', 'Environments an agent is not deployed to')}
            </div>
            <div className="tiles" aria-label="Health">
                <div className="tiles-title">Health</div>
                {tile('Healthy', counts.healthy, 'tone-ok', 'Fleets report the release Ready')}
                {tile('Progressing', counts.progressing, 'tone-info', 'Distributed or applied, not Ready yet')}
                {tile('Degraded', counts.degraded, 'tone-bad', 'A fleet refused or failed the release')}
                {tile('Agents behind', counts.agentsOutOfDate, 'tone-warn', 'A newer version exists than the one deployed, or a fleet lags')}
            </div>
            <div className="refresh">
                <span className="muted">updated {age}{refreshing ? ' …' : ''}</span>
                <button onClick={onRefresh}>Refresh</button>
                <label><input type="checkbox" checked={!paused} onChange={e => onPause(!e.target.checked)}/> live</label>
            </div>
        </div>
    )
}
