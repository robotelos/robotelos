import {useState} from 'react'
import ProtocolConsole from './App'
import ManagementApp from './management/ManagementApp'

type View = 'protocol' | 'management'

// The console has two parts: the protocol console (clients of the conversation protocol) and the
// management view (the control plane: agents, environments, fleets). Both stay mounted while
// hidden, so a switch never drops a connection.
export default function Shell() {
    const [view, setView] = useState<View>('protocol')
    return (
        <div className="shell">
            <nav className="shell-nav" role="tablist" aria-label="Robotelos console">
                <span className="shell-brand">
                    <img className="shell-brand-mark light" src="/brand/logo-symbol-light.svg" alt="" />
                    <img className="shell-brand-mark dark" src="/brand/logo-symbol-dark.svg" alt="" />
                    <span>robotelos</span>
                </span>
                <button role="tab" aria-selected={view === 'protocol'} className={view === 'protocol' ? 'on' : ''} onClick={() => setView('protocol')}>Conversations</button>
                <button role="tab" aria-selected={view === 'management'} className={view === 'management' ? 'on' : ''} onClick={() => setView('management')}>Management</button>
            </nav>
            <div className={'shell-view' + (view === 'protocol' ? '' : ' hidden')}><ProtocolConsole/></div>
            <div className={'shell-view' + (view === 'management' ? '' : ' hidden')}><ManagementApp/></div>
        </div>
    )
}
