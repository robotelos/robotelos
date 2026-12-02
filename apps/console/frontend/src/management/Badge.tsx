import {glyph, tone} from './status'

// A status as a coloured chip with an icon and its word, so that colour is never the only signal.
export function Badge({value, title}: {value: string; title?: string}) {
    return <span className={'badge tone-' + tone(value)} title={title}>{glyph(value)} {value}</span>
}
