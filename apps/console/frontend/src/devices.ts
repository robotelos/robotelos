// Choosing audio devices for a call: which entry of a device list is active, how to label
// it, and whether the output can be chosen at all. Pure functions, so they are tested
// without a browser.

type Device = {deviceId: string; label: string}

// chooseActive returns the device to show as selected: the active one while it is still in
// the list, else the system default entry, else the first device, else ''.
export function chooseActive(list: Device[], active: string | undefined): string {
    if (active && list.some(d => d.deviceId === active)) return active
    if (list.some(d => d.deviceId === 'default')) return 'default'
    return list[0]?.deviceId ?? ''
}

// deviceLabel is the name the browser gives once access is granted; before that devices have
// no name, and they are numbered from one so that a person can still tell them apart.
export function deviceLabel(d: Device, index: number, kind: string): string {
    return d.label || `${kind} ${index + 1}`
}

// canChooseOutput says whether an audio element can be sent to another device (setSinkId).
// Pass an audio element or its prototype.
export function canChooseOutput(el: {setSinkId?: unknown} | undefined): boolean {
    return typeof el?.setSinkId === 'function'
}
