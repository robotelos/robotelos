// Shape of the "view:<sessionId>" events emitted by the Go hub (ViewDTO in hub.go).
export interface Participant { id: string; display: string; kind: string; role: string }
export interface Message {
    eventId: string; type: string; sender: string; senderName: string
    text: string; createdAt: string; mine: boolean; replyTo?: string
    interrupted?: boolean; playedMs?: number; totalMs?: number; heardText?: string
}
export interface Surface { id: string; anchorEventId?: string; obligationId?: string; revision: number; messages: any[]; fallback: string }
export interface Obligation {
    id: string; status: string; version: number; summary: string; answer?: string
    kind?: string; options?: {id: string; label: string; description?: string}[]; selected?: string
}
export interface Progress { conversationId: string; key: string; text: string }
export interface View {
    sessionId: string; conversationId: string; cursor: number
    status: 'live' | 'closed' | 'resnapshot' | 'gap' | 'slow'; upToDate: boolean; error?: string
    participants: Participant[]; messages: Message[]; surfaces: Surface[]; obligations: Obligation[]; events: string[]
}
