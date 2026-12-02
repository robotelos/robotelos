import {useEffect, useRef, useState} from 'react'
import {Room, RoomEvent, Track} from 'livekit-client'
import {main} from '../wailsjs/go/models'
import {canChooseOutput, chooseActive, deviceLabel} from './devices'

// The person's side of a call: the browser (here: the WebView) is a WebRTC client of the
// LiveKit room. The voice gateway is the agent in the same room; it speaks into the room and
// sends captions on the data channel. The same conversation is shown as text by the other
// client panes of the same person.

const CAPTION_TOPIC = 'robotelos.caption'

type Line = {role: 'user' | 'agent'; text: string}

type Props = {
    info: main.VoiceInfo
    title: string
    onClose: () => void
}

export function VoicePane({info, title, onClose}: Props) {
    const [status, setStatus] = useState<'connecting' | 'live' | 'ended' | 'error'>('connecting')
    const [error, setError] = useState('')
    const [micOn, setMicOn] = useState(false)
    const [lines, setLines] = useState<Line[]>([])
    const [mics, setMics] = useState<MediaDeviceInfo[]>([])
    const [micId, setMicId] = useState('')
    const [speakers, setSpeakers] = useState<MediaDeviceInfo[]>([])
    const [speakerId, setSpeakerId] = useState('')
    const [interim, setInterim] = useState('')
    const roomRef = useRef<Room | null>(null)
    const audioHost = useRef<HTMLDivElement>(null)
    const endRef = useRef<HTMLDivElement>(null)

    useEffect(() => {
        const room = new Room()
        roomRef.current = room
        let cancelled = false

        room.on(RoomEvent.TrackSubscribed, track => {
            if (track.kind === Track.Kind.Audio && audioHost.current) {
                const el = track.attach()
                el.autoplay = true
                audioHost.current.appendChild(el)
            }
        })
        room.on(RoomEvent.TrackUnsubscribed, track => track.detach().forEach(el => el.remove()))
        // Devices can be plugged in and out during a call; labels exist once access is granted.
        const loadDevices = async () => {
            try {
                const inputs = await Room.getLocalDevices('audioinput', false)
                if (cancelled) return
                setMics(inputs)
                setMicId(chooseActive(inputs, room.getActiveDevice('audioinput')))
            } catch {
                // no device list: the default microphone is used
            }
            if (!canChooseOutput(HTMLMediaElement.prototype)) return
            try {
                const outputs = await Room.getLocalDevices('audiooutput', false)
                if (cancelled) return
                setSpeakers(outputs)
                setSpeakerId(chooseActive(outputs, room.getActiveDevice('audiooutput')))
            } catch {
                // no device list: the default speaker is used
            }
        }
        room.on(RoomEvent.MediaDevicesChanged, () => void loadDevices())
        room.on(RoomEvent.Disconnected, () => !cancelled && setStatus(s => (s === 'error' ? s : 'ended')))
        room.on(RoomEvent.DataReceived, (payload, _participant, _kind, topic) => {
            if (topic !== CAPTION_TOPIC) return
            try {
                const c = JSON.parse(new TextDecoder().decode(payload)) as {role: 'user' | 'agent'; text: string; final: boolean}
                if (c.role === 'user' && !c.final) {
                    setInterim(c.text) // what the recognizer hears right now
                } else {
                    if (c.role === 'user') setInterim('')
                    setLines(prev => [...prev, {role: c.role, text: c.text}])
                }
            } catch {
                // not a caption
            }
        })

        void (async () => {
            try {
                await room.connect(info.livekitUrl, info.userToken)
                if (cancelled) return
                setStatus('live')
                try {
                    await room.localParticipant.setMicrophoneEnabled(true)
                    setMicOn(true)
                } catch (e) {
                    setError('The microphone is not available: ' + String(e) + ' You can still read the agent and type in the other client.')
                }
                await loadDevices() // after the microphone, so that the browser gives the devices their names
            } catch (e) {
                if (!cancelled) {
                    setStatus('error')
                    setError('Could not join the call: ' + String(e))
                }
            }
        })()

        return () => {
            cancelled = true
            void room.disconnect()
            roomRef.current = null
        }
    }, [info.livekitUrl, info.userToken])

    useEffect(() => {
        endRef.current?.scrollIntoView({block: 'end'})
    }, [lines, interim])

    const chooseMic = async (id: string) => {
        const room = roomRef.current
        if (!room) return
        try {
            await room.switchActiveDevice('audioinput', id)
            setMicId(id)
            setError('')
        } catch (e) {
            setError('Could not switch the microphone: ' + String(e))
        }
    }

    const chooseSpeaker = async (id: string) => {
        const room = roomRef.current
        if (!room) return
        try {
            await room.switchActiveDevice('audiooutput', id)
            setSpeakerId(id)
            setError('')
        } catch (e) {
            setError('Could not switch the speaker: ' + String(e))
        }
    }

    const toggleMic = async () => {
        const room = roomRef.current
        if (!room) return
        try {
            await room.localParticipant.setMicrophoneEnabled(!micOn)
            setMicOn(!micOn)
        } catch (e) {
            setError(String(e))
        }
    }

    return (
        <div className="client visible voice" data-testid="voice-pane">
            <div className="client-head">
                <span className="who">{title}</span>
                <span className="badge transport">VOICE</span>
                <span className={'badge ' + (status === 'live' ? 'ok' : status === 'connecting' ? '' : 'bad')}>{status}</span>
                <span className="badge">{info.room}</span>
                <div className="spacer"/>
                {mics.length > 0 && (
                    <select data-testid="mic-select" title="Microphone" value={micId} onChange={e => void chooseMic(e.target.value)}>
                        {mics.map((d, i) => <option key={d.deviceId} value={d.deviceId}>{deviceLabel(d, i, 'Microphone')}</option>)}
                    </select>
                )}
                {speakers.length > 0 && (
                    <select data-testid="speaker-select" title="Speaker" value={speakerId} onChange={e => void chooseSpeaker(e.target.value)}>
                        {speakers.map((d, i) => <option key={d.deviceId} value={d.deviceId}>{deviceLabel(d, i, 'Speaker')}</option>)}
                    </select>
                )}
                <button disabled={status !== 'live'} onClick={() => void toggleMic()}>{micOn ? 'Mute' : 'Unmute'}</button>
                <button onClick={onClose}>Hang up</button>
            </div>
            {error && <div className="notice bad">{error}</div>}
            <div className="timeline">
                {lines.length === 0 && !interim && status === 'live' && <div className="empty-hint">Say something. The agent answers aloud, and the words appear here.</div>}
                {lines.map((l, i) => (
                    <div key={i} className={'msg ' + (l.role === 'user' ? 'mine' : 'theirs')}>
                        <div className="who">{l.role === 'user' ? 'You (spoken)' : 'Agent'}</div>
                        {l.text}
                    </div>
                ))}
                {interim && <div className="msg mine interim"><div className="who">You (speaking…)</div>{interim}</div>}
                <div ref={endRef}/>
            </div>
            <div ref={audioHost} style={{display: 'none'}}/>
        </div>
    )
}
