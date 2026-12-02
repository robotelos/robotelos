export type AgentRow = {
  id: string
  type: string
  task: string
  model: string
  status: 'running' | 'done'
  ctx: number
  out: number
  calls: number
  startedAt: number
  seconds?: number
}

export type LogRow = { at: string; who: string; text: string }

export type VerdictRow = { id: string; at: string; prompt: string; verdict: string }

export type SkillRow = { name: string; source: string; by: string; count: number }

declare module 'claude-code' {
  interface PluginState {
    'agent-stack': {
      agents: AgentRow[]
      tools: Record<string, number>
      log: LogRow[]
      skills: SkillRow[]
      verdicts: VerdictRow[]
      advisorRuns: number
      mainModel: string
      mainCtx: number
    }
  }
}
