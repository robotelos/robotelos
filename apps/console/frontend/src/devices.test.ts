import {describe, expect, it} from 'vitest'
import {canChooseOutput, chooseActive, deviceLabel} from './devices'

const dev = (deviceId: string, label = ''): {deviceId: string; label: string} => ({deviceId, label})

describe('chooseActive', () => {
    it('keeps the active device while it is still plugged in', () => {
        expect(chooseActive([dev('a'), dev('b')], 'b')).toBe('b')
    })
    it('falls back to the system default when the active device is gone', () => {
        expect(chooseActive([dev('a'), dev('default'), dev('b')], 'gone')).toBe('default')
    })
    it('falls back to the first device when there is no default entry', () => {
        expect(chooseActive([dev('a'), dev('b')], undefined)).toBe('a')
    })
    it('is empty when there is no device', () => {
        expect(chooseActive([], 'a')).toBe('')
    })
})

describe('deviceLabel', () => {
    it('uses the label the browser gives once access is granted', () => {
        expect(deviceLabel(dev('a', 'Headset'), 0, 'Speaker')).toBe('Headset')
    })
    it('numbers unnamed devices from one, so a person can tell them apart', () => {
        expect(deviceLabel(dev('a'), 0, 'Speaker')).toBe('Speaker 1')
        expect(deviceLabel(dev('b'), 1, 'Speaker')).toBe('Speaker 2')
    })
})

describe('canChooseOutput', () => {
    it('is true only where an audio element can be sent to another device', () => {
        expect(canChooseOutput({setSinkId: () => Promise.resolve()})).toBe(true)
        expect(canChooseOutput({})).toBe(false)
        expect(canChooseOutput(undefined)).toBe(false)
    })
})
