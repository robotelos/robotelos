import {describe, expect, it} from 'vitest'
import {ago, awaitsDecision, cellTitle, matches, nextEnvironment, shortDigest, tone, type Cell, type Row} from './status'

const cell = (o: Partial<Cell> = {}): Cell => ({environment: 'dev', enabled: true, deployed: true, revoked: false, version: 1, generation: 1,
    sync: 'Synced', health: 'Healthy', reason: '', ...o})
const row = (name: string, cells: Cell[], o: Partial<Row> = {}): Row => ({agentId: name, name, latestVersion: 1, outOfDate: false, cells, ...o})

describe('matches', () => {
    const healthy = row('support', [cell()])
    const lagging = row('billing', [cell({sync: 'OutOfSync'})], {outOfDate: true})
    const broken = row('triage', [cell({health: 'Degraded'})])
    const silent = row('research', [cell({sync: 'Unknown', health: 'Progressing'})])
    const nowhere = row('draft', [cell({deployed: false, sync: 'NotDeployed', health: 'Missing'})])

    it('shows everything by default', () => {
        for (const r of [healthy, lagging, broken, silent, nowhere]) expect(matches(r, 'all', '')).toBe(true)
    })
    it('needs attention is everything that is not synced and healthy, or behind its latest version', () => {
        expect(matches(healthy, 'attention', '')).toBe(false)
        expect([lagging, broken, silent].every(r => matches(r, 'attention', ''))).toBe(true)
        expect(matches(row('old', [cell()], {outOfDate: true}), 'attention', '')).toBe(true)
        expect(matches(nowhere, 'attention', '')).toBe(false)
    })
    it('not up to date covers a fleet that is behind and a fleet that has not reported', () => {
        expect(matches(lagging, 'out-of-sync', '')).toBe(true)
        expect(matches(silent, 'out-of-sync', '')).toBe(true)
        expect(matches(healthy, 'out-of-sync', '')).toBe(false)
    })
    it('degraded and not deployed are distinct', () => {
        expect(matches(broken, 'degraded', '')).toBe(true)
        expect(matches(lagging, 'degraded', '')).toBe(false)
        expect(matches(nowhere, 'not-deployed', '')).toBe(true)
        expect(matches(healthy, 'not-deployed', '')).toBe(false)
    })
    it('ignores a revoked deployment when judging what is deployed', () => {
        expect(matches(row('gone', [cell({revoked: true, sync: 'OutOfSync'})]), 'out-of-sync', '')).toBe(false)
        expect(matches(row('gone', [cell({revoked: true})]), 'not-deployed', '')).toBe(true)
    })
    it('searches names without regard to case or surrounding space', () => {
        expect(matches(healthy, 'all', '  SUPP ')).toBe(true)
        expect(matches(healthy, 'all', 'bill')).toBe(false)
    })
})

describe('tone', () => {
    it('keeps sync and health apart from each other and gives an unknown value no alarm', () => {
        expect(tone('Synced')).toBe('ok')
        expect(tone('OutOfSync')).toBe('warn')
        expect(tone('Degraded')).toBe('bad')
        expect(tone('Progressing')).toBe('info')
        expect(tone('Something new')).toBe('muted')
    })
})

describe('nextEnvironment', () => {
    const envs = [{name: 'dev', enabled: true}, {name: 'stg', enabled: false}, {name: 'prod', enabled: true}]
    it('skips a disabled environment', () => expect(nextEnvironment(envs, 'dev')).toBe('prod'))
    it('has none after the last, or for an unknown start', () => {
        expect(nextEnvironment(envs, 'prod')).toBe('')
        expect(nextEnvironment(envs, 'nope')).toBe('')
    })
})

describe('ago', () => {
    const now = Date.parse('2026-11-17T12:00:00Z')
    it('says how old a reading is', () => {
        expect(ago('2026-11-17T11:59:59Z', now)).toBe('just now')
        expect(ago('2026-11-17T11:59:30Z', now)).toBe('30 s ago')
        expect(ago('2026-11-17T11:50:00Z', now)).toBe('10 min ago')
        expect(ago('2026-11-17T09:00:00Z', now)).toBe('3 h ago')
    })
    it('does not claim freshness for a missing or broken time, or a clock in the future', () => {
        expect(ago('', now)).toBe('never')
        expect(ago('garbage', now)).toBe('never')
        expect(ago('2026-11-17T12:00:30Z', now)).toBe('just now')
    })
})

describe('small helpers', () => {
    it('shortens a digest', () => expect(shortDigest('sha256:0123456789abcdef')).toBe('0123456789'))
    it('has no digest for nothing', () => expect(shortDigest('')).toBe(''))
    it('explains a cell', () => {
        expect(cellTitle(cell({environment: 'prod', deployed: false}))).toContain('Nothing is deployed to prod')
        expect(cellTitle(cell({version: 2, generation: 5, reason: '1 fleet does not run the desired release yet'}))).toContain('1 fleet does not')
    })
    it('knows which promotions wait for a person', () => {
        expect(awaitsDecision('awaiting_approval')).toBe(true)
        expect(awaitsDecision('approved')).toBe(false)
        expect(awaitsDecision('succeeded')).toBe(false)
    })
})
