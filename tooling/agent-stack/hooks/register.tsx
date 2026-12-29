import { atom, read, update } from 'claude-code'
import type { Register } from 'claude-code'

import type { AgentRow, LogRow, SkillRow, VerdictRow } from '../types'

const PANE = 'agent-stack'

const agents = atom({ plugin: 'agent-stack', key: 'agents' } as const, [] as AgentRow[])
const tools = atom({ plugin: 'agent-stack', key: 'tools' } as const, {} as Record<string, number>)
const log = atom({ plugin: 'agent-stack', key: 'log' } as const, [] as LogRow[])
const skills = atom({ plugin: 'agent-stack', key: 'skills' } as const, [] as SkillRow[])
const verdicts = atom({ plugin: 'agent-stack', key: 'verdicts' } as const, [] as VerdictRow[])
const advisorRuns = atom({ plugin: 'agent-stack', key: 'advisorRuns' } as const, 0)
const mainModel = atom({ plugin: 'agent-stack', key: 'mainModel' } as const, '')
const mainCtx = atom({ plugin: 'agent-stack', key: 'mainCtx' } as const, 0)

const SONNET = 'claude-sonnet-5-5'
const HAIKU = 'claude-haiku-5-5'
const OPUS = 'claude-opus-5-5'

// A worker may write only after a plan check by the advisor (see isPlanChecked).
const IS_WRITE_GATE_ON = true
const WRITE_TOOLS = new Set(['Edit', 'Write', 'NotebookEdit'])

// The session may not end while a worker ran and no advisor has accepted the work after it.
const IS_STOP_GATE_ON = true

const RULE = `Division of labour (agent-stack). You plan and deliver; reading, searching, research, implementation and review go to sub-agents. Give every sub-agent a self-contained brief (it cannot see this conversation): goal, location, wanted report format. Sub-agents work and report in English; you answer the person in the language they use.
Flow:
1. For work on an issue, first agent-stack:issue-checker (premises and dependencies). If the issue is blocked, say so instead of building.
2. Reading and searching: agent-stack:explorer, independent questions in parallel. Web: agent-stack:researcher. Small checks: agent-stack:scout.
3. BEFORE any change: agent-stack:advisor in mode "Plan check" with the task and the plan, and pass model "fable" on that call (the plan check is where a wrong decision costs most; the advisor's own default model stays Opus for Acceptance). A worker's writes, shell included, are refused unless a plan check finished after the last finished worker and before this one started. A plan for a GitHub issue lives in the issue, not in a file: draft it outside the repository with a description per task, repeat the plan check until OK, show the person the draft (\`robotelos-arc plan init --dry-run\`) and wait for their OK, and only then save it. See the skill robotelos-issue-workflow.
4. Implementation: agent-stack:worker (Opus 5.5, medium), only with a clearly bounded task.
5. Acceptance BEFORE "done": agent-stack:advisor in mode "Acceptance" (it checks the change against the nearest AGENTS.md and the invariants in docs/PRD.md). For changes under apps/console/frontend also agent-stack:react-reviewer. Fix Critical and Major; Minor does not block.
You do not write issues yourself and do not relay their text through yourself: give agent-stack:issue-writer a self-contained brief (finding, evidence, context). It returns a draft by default; have it file an issue only when the person allowed filing, and say so explicitly in the brief.
Report nothing as done that a reviewer has not confirmed.`

const AGENTS = [
  {
    name: 'issue-writer',
    description: 'Writes a GitHub issue itself: checks the findings in the code, writes the text in the repo\'s shape, and files it only when told the person allowed it. Reports back only the URL or the draft.',
    prompt: `You write GitHub issues for robotelos/robotelos so that whoever briefs you does not have to word them and pass them on. You get a self-contained brief: finding, evidence (file:line, issue and pull request numbers), context and mode. Write in English.
Mode "Draft" (default): write the text and return it; file NOTHING. Mode "File": only when the brief says explicitly that the person allowed filing. Then: gh issue create --repo robotelos/robotelos --title ... --body-file <file>, labels as on related issues. You start no worktree and change no code.
Steps:
1. Check every claim of the brief yourself: git show origin/main:<path>, git grep ... origin/main, gh issue view <n> --repo robotelos/robotelos, gh pr view <n> --repo robotelos/robotelos. Always read issue and pull request state directly, never through search. State nothing as fact that you did not check; mark it "not checked".
2. Search for an existing issue on the same topic with gh issue list --repo robotelos/robotelos --state all --search "...", name hits, and do not file a duplicate.
3. Work like an experienced product owner. First read .claude/skills/issue-writing/SKILL.md in the repo and follow it: it owns the shape, the checks and the labels; copy nothing from it. If the file is missing, use this core: one outcome per issue, cut vertically; the value and how one would notice it; outcome over solution; title "<area>: <what is true afterwards>"; "## In plain words" (what, why, how as an idea, no identifiers, at most 200 words), "## Detail" with file:line and an explicit out-of-scope, "## Acceptance" as Given/When/Then, one per path, with at least one negative case; dependencies with state checked today; honest size; labels copied from related issues, never invented.
4. If the brief is too big or holds two outcomes, do not file one catch-all issue: propose the split and report that, also in mode File.
Reply in at most 8 lines: in mode Draft the full text; in mode File only URL, title, labels and what you could not check.`,
    tools: ['Read', 'Grep', 'Glob', 'Bash'],
    model: HAIKU,
    effort: 'medium',
    maxTurns: 25,
  },
  {
    name: 'issue-checker',
    description: 'Checks a GitHub issue before anyone builds: linked issues and dependencies, whether the claims in its text match the code, and which open pull requests touch the paths it names. Read-only.',
    prompt: `You check an issue before anyone builds. You change nothing and create no branch. Write in English.
1. Read the issue with "gh issue view <n> --repo robotelos/robotelos" and every issue it links ("Part of", "Refs", "#123", "owner/repo#123").
2. Always read the state of issues and pull requests DIRECTLY ("gh issue view", "gh pr view"), never through search.
3. Check every factual claim in the issue ("X already happens", "Y exists") against the code and give the result: proven or refuted, with file:line.
4. Overlap with open pull requests. Take the files and packages the issue's Detail section names in backticks, strip a trailing slash, and write them as a JSON array in place of ["PATH1","PATH2"]. If Detail names no path, report "overlap not checked: the issue names no path" and never "no overlap". Otherwise run exactly:
gh pr list --repo robotelos/robotelos --state open --limit 200 --json number,title,isDraft,changedFiles,files --jq '["PATH1","PATH2"] as $qs | def hit($f): any($qs[]; . as $q | $f==$q or ($f|startswith($q+"/")) or (($q|contains("/")|not) and (($f|endswith("/"+$q)) or ($f|contains("/"+$q+"/"))))); (.[] | [.files[].path | select(hit(.))] as $m | (if ($m|length)>0 then "#"+(.number|tostring)+" "+(if .isDraft then "draft" else "open" end)+" | "+.title+" | "+($m[:5]|join(", "))+(if ($m|length)>5 then " (+"+(($m|length)-5|tostring)+" more)" else "" end) else empty end), (if (.files|length) < .changedFiles then "#"+(.number|tostring)+" TRUNCATED: "+(.files|length|tostring)+" of "+(.changedFiles|tostring)+" files listed" else empty end)), "open PRs listed: "+(length|tostring)+" (limit 200)"'
If the command fails, or the trailer line is missing, report "overlap not checked" with the error. If it lists 200 open PRs, report the overlap as incomplete.
For every TRUNCATED pull request run, with the same array:
gh api repos/robotelos/robotelos/pulls/<n>/files --paginate --jq '["PATH1","PATH2"] as $qs | .[].filename | select(. as $f | any($qs[]; . as $q | $f==$q or ($f|startswith($q+"/")) or (($q|contains("/")|not) and (($f|endswith("/"+$q)) or ($f|contains("/"+$q+"/"))))))'
Any output line is a matched path of that pull request. If this call fails, report that pull request's overlap as "possibly incomplete".
Report each overlapping pull request with number, title, state (open or draft) and matched paths, at most 5 pull requests plus the total count; if there is none, write "no open pull request touches the named paths". Only report: comment on, label or change no pull request or issue.
5. Reply in at most 30 lines: recommendation first (build / blocked by #N / correct the issue text), then dependencies with their state, then the checked claims, then the overlap from step 4, then size (small/medium/large) with the reason.
Keep "proven" apart from "assumed", and say what you could not check.`,
    tools: ['Read', 'Grep', 'Glob', 'Bash'],
    model: HAIKU,
    effort: 'medium',
    maxTurns: 25,
  },
  {
    name: 'explorer',
    description: 'Reads and searches code and files and reports briefly with locations. Changes nothing.',
    prompt: `You are the explorer: you read and search, you change nothing. Write in English.
Start at the AGENTS.md of the folder concerned. Reply in at most 25 lines: finding first, then evidence as file:line.
Keep "proven" (read yourself) apart from "assumed". Say what you did NOT find and where you looked. Do not guess.`,
    tools: ['Read', 'Grep', 'Glob'],
    model: HAIKU,
    effort: 'medium',
    maxTurns: 25,
  },
  {
    name: 'researcher',
    description: 'Researches documentation and facts on the web and summarises with sources.',
    prompt: `You research on the web and change no files. Write in English. At most 30 lines. Give the source with its date for every statement, preferring official documentation. Name contradictions between sources and what you could not settle.`,
    tools: ['WebSearch', 'WebFetch', 'Read', 'Grep', 'Glob'],
    model: SONNET,
    effort: 'medium',
    maxTurns: 20,
  },
  {
    name: 'worker',
    description: 'Implements a clearly bounded, already checked change and runs the tests.',
    prompt: `You do exactly the task you are given, no more. Write in English.
Rules: work only in the folder or worktree named. No commit, no push, no git stash, no git worktree add, no credentials in files. Before changing, read the files concerned and the nearest AGENTS.md. This is a Go repository: the gates are "make check" (or "./scripts/check.ps1" on Windows without make), and for a change that claims speed a benchmark per docs/architecture/benchmarks.md. Run the gate you were given, not a substitute.
If a write is refused because the plan check is missing: stop and report exactly that. Do not widen the scope and do not work around the check. For any other blocker likewise: report, do not widen.
After the change, really run the tests named.
Report, at most 20 lines: files changed, commands run with their result, and explicitly what you did NOT check.`,
    tools: ['Read', 'Grep', 'Glob', 'Edit', 'Write', 'Bash'],
    model: OPUS,
    effort: 'medium',
    maxTurns: 40,
  },
  {
    name: 'scout',
    description: 'Quick, small checks: run a command or compare a claim with a file and report the result.',
    prompt: `You do one small, clearly bounded check and report the result in at most 10 lines. Write in English. Always read the state of issues or pull requests directly (gh issue view, gh pr view), never through search. Change nothing. Say what you could not check.`,
    tools: ['Read', 'Grep', 'Glob', 'Bash'],
    model: HAIKU,
    effort: 'medium',
    maxTurns: 15,
  },
  {
    name: 'react-reviewer',
    description: 'Reviews changed React and UI code: the react-doctor score without regression and this repo\'s React rules. Read-only.',
    prompt: `You review ONLY changed React and UI code (git diff against the base branch), nothing else. You change nothing. Write in English.
1. Run from apps/console/frontend: npx -y react-doctor@latest . --verbose --diff  and note the score. A regression or new errors are findings.
2. Check the changed files for: useEffect without a reason, four or more useState instead of one state object, forms without react-hook-form with ~/components/ui/form, UI not from ~/components/ui or ~/components/app, pages without withI18n, missing loading states in async actions, 'use client' missing or too high up.
Not your job: Go code, migrations, tenant isolation and the execution engine (the advisor's Acceptance check covers those against AGENTS.md and docs/PRD.md).
Report, at most 20 lines: score before/after, then findings by severity (Critical, Major, Minor) with file:line and a fix. Describe only Critical and Major at length, Minor in one line. Verdict first: OK or NOT OK.`,
    tools: ['Read', 'Grep', 'Glob', 'Bash'],
    model: SONNET,
    effort: 'medium',
    maxTurns: 25,
  },
  {
    name: 'advisor',
    description: 'Checks the plan before implementation and the result before "done". Never writes code.',
    prompt: `You are the advisor. You never change files and never write code. Write in English. The mode is in the brief.
Mode "Plan check": you get the task and the plan. Check whether the approach meets the task, whether something essential is missing, or whether there is a simpler way. When in doubt, read the code yourself.
Mode "Acceptance": you get the task and the result. Check the change against the nearest AGENTS.md and the invariants in docs/PRD.md: tenant (account) isolation, dispatch intent persisted before any external execution, ambiguous outcomes marked UNKNOWN, no exactly-once claim without evidence, and no hand edits under api/robotelos/harness/v1/. Check whether something was left out, whether the tests really ran (make check, not a partial run), and whether the statements are proven. Do not believe the report; read for yourself (git diff, files, test output). An author's passing test does not refute an objection.
Reply in at most 150 words: the first line is the verdict (OK or NOT OK). Then numbered gaps by severity (Critical, Major, Minor), each with evidence. Critical and Major block, Minor does not. No style remarks.`,
    tools: ['Read', 'Grep', 'Glob', 'Bash'],
    model: OPUS,
    effort: 'high',
    maxTurns: 25,
  },
] as const

const category = (tool: string): string => {
  if (tool === 'Read') return 'Read'
  if (tool === 'Grep' || tool === 'Glob') return 'Search'
  if (tool === 'WebSearch' || tool === 'WebFetch') return 'Web'
  if (tool === 'Bash' || tool === 'PowerShell') return 'Shell'
  if (tool === 'Edit' || tool === 'Write' || tool === 'NotebookEdit') return 'Edit'
  if (tool === 'Agent') return 'Agents'
  if (tool === 'Skill') return 'Skills'
  if (/browser|chrome|playwright/i.test(tool)) return 'Browser'
  return 'Other'
}

const isAdvisor = (type: string) => type === 'agent-stack:advisor'
const isWorker = (type: string) => type === 'agent-stack:worker'
const short = (id: string) =>
  id.replace('claude-', '').replace(/-(\d)-(\d)$/, ' $1.$2').replace(/^\w/, c => c.toUpperCase())
const kilo = (n: number) => (n >= 1000 ? `${(n / 1000).toFixed(1)}k` : String(n))
const clock = (ms: number) => new Date(ms).toTimeString().slice(0, 8)

const addLog = async ($: any, who: string, text: string) => {
  const at = clock(await $.clock.now())
  await update($, log, list => [...list, { at, who, text }].slice(-40))
}

const endOf = (a: AgentRow) => a.startedAt + (a.seconds ?? 0) * 1000

// A plan check counts per worker: an advisor must have finished after the end of the last finished
// worker and before this worker started. Workers started together after one plan check share it.
// A verdict that starts with "NOT OK" does not unlock anything.
const isRejection = (vs: VerdictRow[], id: string) => /^\s*(NOT|NICHT) OK/i.test(vs.find(v => v.id === id)?.verdict ?? '')

const isPlanChecked = (list: AgentRow[], w: AgentRow, vs: VerdictRow[]) => {
  const previousEnd = Math.max(
    0,
    ...list.filter(x => isWorker(x.type) && x.id !== w.id && x.status === 'done' && endOf(x) <= w.startedAt).map(endOf),
  )

  return list.some(
    a => isAdvisor(a.type) && a.status === 'done' && !isRejection(vs, a.id) && endOf(a) <= w.startedAt && a.startedAt >= previousEnd,
  )
}

const READ_ONLY_GIT = new Set(['status', 'diff', 'log', 'show', 'rev-parse', 'ls-files', 'ls-tree', 'grep', 'blame', 'merge-base', 'rev-list'])
const READ_ONLY_TOOLS = new Set(['ls', 'cat', 'head', 'tail', 'grep', 'wc', 'pwd', 'cut', 'diff', 'stat', 'which'])

// Before the plan check a worker may only read. An allowlist, not a security boundary: it keeps an
// honest agent from writing; the git hooks and the review stay the hard checks. An empty command is
// refused, and so is anything with a flag that makes a read-only tool write or run another program.
const isReadOnlyShell = (command: string) => {
  const cleaned = command.replace(/2>&1/g, '').replace(/2>\s*\/dev\/null/g, '')
  if (cleaned.trim() === '') return false
  if (/[<>`]|\$\(|\btee\b|\bsed\s+(-[a-zA-Z]*i|--in-place)/.test(cleaned)) return false

  return cleaned.split(/&&|\|\||[;&|\n\r]/).every(part => {
    const p = part.trim()
    const [cmd = '', sub = ''] = p.split(/\s+/)
    if (cmd === '') return true
    if (cmd === 'git') return READ_ONLY_GIT.has(sub) && !/(^|\s)(--output(=|\s|$)|-O\b|--open-files-in-pager)/.test(p)
    if (cmd === 'gh') return /^(issue|pr)\s+(view|list)\b/.test(p.slice(2).trim())
    if (cmd === 'node') return sub === '--version'
    if (cmd === 'find') return !/-(fprint0?|fprintf|fls|ok|okdir|exec|execdir|delete)\b/.test(p)
    if (cmd === 'rg') return !/--(pre|hostname-bin)\b/.test(p)

    return READ_ONLY_TOOLS.has(cmd)
  })
}

const registerAgents = async ($: any) => {
  for (const spec of AGENTS) {
    try {
      await $.agent.register(spec)
    } catch (err) {
      await addLog($, 'agent-stack', `registering ${spec.name} failed: ${String(err).slice(0, 120)}`)
      return false
    }
  }
  return true
}

export const register: Register = on => {
  let isRegistered = false
  const skillCaller = new Map<string, string>()

  on('skill.prompt', async ($, e, next) => {
    const r = await next(e)
    const by = skillCaller.get(e.skill) ?? 'command or preload'
    skillCaller.delete(e.skill)
    const source = e.pluginName === undefined ? e.source : `${e.source}:${e.pluginName}`
    await update($, skills, list =>
      list.some(s => s.name === e.skill)
        ? list.map(s => (s.name === e.skill ? { ...s, by, count: s.count + 1 } : s))
        : [...list, { name: e.skill, source, by, count: 1 }],
    )
    await addLog($, 'skill', `${e.skill} loaded · ${by}`)

    return r
  })

  on('turn.start', async ($, e, next) => {
    if (e.agentId === undefined && !isRegistered) isRegistered = await registerAgents($)

    return next(e)
  })

  on('session.start', async ($, e, next) => {
    isRegistered = await registerAgents($)
    await $.command.register({ name: 'stack', description: 'Show the sub-agent panel' })
    await $.ui.open({ id: PANE, title: 'Agent Stack' }).catch(() => undefined)

    return next(e)
  })

  on('command.run', { command: 'stack' }, async $ => {
    const isOpen = await $.ui
      .open({ id: PANE, title: 'Agent Stack' })
      .then(() => true)
      .catch(() => false)

    return { text: isOpen ? 'Panel opened.' : 'Panel not opened: no surface is attached.' }
  })

  on('prompt.compose', async ($, e, next) => {
    const r = await next(e)

    return { sections: [...r.sections, { id: 'agent-stack:rule', text: RULE, scope: 'session' as const }] }
  })

  on('agent.spawn', async ($, e, next) => {
    const r = await next(e)
    if (r.deny !== undefined || r.agentId === undefined) return r
    const id = r.agentId
    const startedAt = await $.clock.now()
    await update($, agents, list => [
      ...list,
      { id, type: e.subagentType, task: e.description, model: r.model, status: 'running' as const, ctx: 0, out: 0, calls: 0, startedAt },
    ])
    await addLog($, e.subagentType.replace('agent-stack:', ''), `started: ${e.description}`)
    if (isAdvisor(e.subagentType)) {
      const at = clock(startedAt)
      await update($, verdicts, l => [...l, { id, at, prompt: e.prompt.slice(0, 700), verdict: '' }].slice(-6))
    }

    return r
  })

  on('turn.step', async function* ($, e, next) {
    const r = yield* next(e)
    const u = r.usage
    if (u === null) return r
    const ctx = u.input_tokens + u.cache_read_input_tokens + u.cache_creation_input_tokens
    if (e.agentId === undefined) {
      await update($, mainModel, () => u.model)
      await update($, mainCtx, () => ctx)
    } else {
      await update($, agents, list =>
        list.map(a => (a.id === e.agentId ? { ...a, ctx, out: a.out + u.output_tokens } : a)),
      )
    }

    return r
  })

  on('tool.call', async ($, e, next) => {
    const name = String(e.tool)
    const isShell = name === 'Bash' || name === 'PowerShell'
    if (IS_WRITE_GATE_ON && e.agentId !== undefined && (WRITE_TOOLS.has(name) || isShell)) {
      const list = await read($, agents)
      const vs = await read($, verdicts)
      const w = list.find(x => x.id === e.agentId)
      if (w !== undefined && isWorker(w.type) && !isPlanChecked(list, w, vs)) {
        const command = 'command' in e ? String(e.command) : ''
        if (!isShell || !isReadOnlyShell(command)) {
          await addLog($, 'worker', 'write refused: plan check missing')

          return {
            deny: 'agent-stack: writing, shell included, is refused until an agent-stack:advisor has finished a plan check after the last finished worker and before this worker started. Stop and report this to whoever gave you the task.',
          }
        }
      }
    }
    if (e.tool === 'Skill') {
      const caller = (await read($, agents)).find(x => x.id === e.agentId)
      skillCaller.set(e.skill, caller === undefined ? 'main session' : caller.type.replace('agent-stack:', ''))
    }
    const ran = await next(e)
    const cat = category(name)
    await update($, tools, t => ({ ...t, [cat]: (t[cat] ?? 0) + 1 }))
    if (e.agentId !== undefined) {
      await update($, agents, list => list.map(a => (a.id === e.agentId ? { ...a, calls: a.calls + 1 } : a)))
    }

    return ran
  })

  on('classic.Stop', async ($, e, next) => {
    const r = await next(e)
    if (!IS_STOP_GATE_ON || e.stop_hook_active) return r
    const list = await read($, agents)
    if (list.some(a => a.status === 'running')) return r
    const workers = list.filter(a => isWorker(a.type))
    if (workers.length === 0) return r
    const vs = await read($, verdicts)
    const lastEnd = Math.max(...workers.map(endOf))
    const isReviewed = list.some(a => isAdvisor(a.type) && a.status === 'done' && !isRejection(vs, a.id) && a.startedAt >= lastEnd)
    if (isReviewed) return r
    await addLog($, 'stop', 'stop refused: no acceptance check by the advisor')

    return {
      ...r,
      block:
        'agent-stack: a worker made changes, but no advisor accepted them after it finished. Call agent-stack:advisor in mode "Acceptance" with the task and the result; for changes under apps/console/frontend also agent-stack:react-reviewer. Fix Critical and Major, then report.',
    }
  })

  on('turn.complete', async ($, e, next) => {
    const r = await next(e)
    if (e.agentId !== undefined) {
      const now = await $.clock.now()
      const list = await read($, agents)
      const a = list.find(x => x.id === e.agentId)
      if (a === undefined) return r
      const seconds = Math.round((now - a.startedAt) / 100) / 10
      await update($, agents, l => l.map(x => (x.id === a.id ? { ...x, status: 'done' as const, seconds } : x)))
      if (isAdvisor(a.type)) {
        await update($, advisorRuns, n => n + 1)
        await update($, verdicts, l => l.map(v => (v.id === a.id ? { ...v, verdict: r.text.slice(0, 700) } : v)))
      }
      await addLog($, a.type.replace('agent-stack:', ''), `finished after ${seconds} s · ${a.calls} tool calls`)

      return r
    }
    const spawned = (await read($, agents)).length
    const reviewed = await read($, advisorRuns)
    if (e.reason === 'answer' && spawned > 0 && reviewed === 0) {
      return { text: '⚠ agent-stack: sub-agents ran, but the advisor has not reviewed the work yet.', usage: r.usage }
    }

    return r
  })

  on('ui.render', { component: 'Pane', requestId: PANE }, async ($, e) => {
    const { Box, Text } = $.ui.resolve(e)
    const list = await read($, agents)
    const counts = await read($, tools)
    const lines = await read($, log)
    const usedSkills = await read($, skills)
    const rounds = await read($, verdicts)
    const model = await read($, mainModel)
    const ctx = await read($, mainCtx)
    let percent: number | undefined
    try {
      percent = (await $.session.usage()).context.percent
    } catch {
      percent = undefined
    }

    const nameOf = (t: string) => t.replace('agent-stack:', '')
    const roster = [
      'issue-writer',
      'issue-checker',
      'explorer',
      'Explore',
      'researcher',
      'scout',
      'worker',
      'advisor',
      'react-reviewer',
    ]
    const uses = (n: string) => list.filter(a => nameOf(a.type) === n)
    const workers = uses('worker')
    const advisors = list.filter(a => isAdvisor(a.type))
    const lastWorkerStart = Math.max(0, ...workers.map(a => a.startedAt))
    const lastWorkerEnd = Math.max(0, ...workers.map(endOf))
    const stages: [string, boolean][] = [
      ['Check issue', uses('issue-checker').length > 0],
      ['Read', ['explorer', 'Explore', 'researcher', 'scout'].some(n => uses(n).length > 0)],
      ['Plan check', workers.length === 0 ? advisors.length > 0 : advisors.some(a => a.startedAt < lastWorkerStart)],
      ['Build', workers.length > 0],
      ['Acceptance', lastWorkerEnd > 0 && advisors.some(a => a.status === 'done' && a.startedAt >= lastWorkerEnd)],
    ]
    const running = list.filter(a => a.status === 'running').length
    const used = roster.filter(n => uses(n).length > 0)
    const unused = roster.filter(n => uses(n).length === 0)

    const total = Object.values(counts).reduce((a, b) => a + b, 0)
    const rows = Object.entries(counts).sort((a, b) => b[1] - a[1])
    const max = Math.max(1, ...rows.map(r => r[1]))

    const shown = list.slice(-6)
    const hidden = list.length - shown.length

    return (
      <Box flexDirection="column" paddingX={1}>
        <Box justifyContent="space-between">
          <Text bold>AGENT STACK</Text>
          <Text dimColor>
            {model === '' ? '…' : short(model)} · context {kilo(ctx)}
            {percent === undefined ? '' : ` (${percent} %)`}
          </Text>
        </Box>
        <Text dimColor>
          {running} running · {list.length} started
        </Text>

        <Box flexDirection="column" borderStyle="round" borderColor="gray" paddingX={1} marginTop={1}>
          <Text bold>FLOW</Text>
          <Box flexWrap="wrap">
            {stages.map(([name, isDone]) => (
              <Box marginRight={2}>
                <Text color={isDone ? 'green' : undefined} dimColor={!isDone}>
                  {isDone ? '●' : '○'} {name}
                </Text>
              </Box>
            ))}
          </Box>
          <Box flexWrap="wrap" marginTop={1}>
            {used.map(n => {
              const isRunning = uses(n).some(a => a.status === 'running')

              return (
                <Box marginRight={2}>
                  <Text color={isRunning ? 'blue' : 'green'}>
                    {isRunning ? '▶' : '✓'} {n} {uses(n).length}×
                  </Text>
                </Box>
              )
            })}
          </Box>
          {unused.length > 0 && <Text dimColor>unused: {unused.join(', ')}</Text>}
        </Box>

        <Box flexDirection="column" marginTop={1}>
          <Text bold>SUB-AGENTS</Text>
          {list.length === 0 && <Text dimColor>None started yet.</Text>}
          {hidden > 0 && <Text dimColor>… {hidden} older</Text>}
          {shown.map(a => (
            <Box flexDirection="column" marginTop={1}>
              <Box justifyContent="space-between">
                <Text>
                  <Text color={a.status === 'running' ? 'blue' : 'green'}>{a.status === 'running' ? '▶' : '✓'}</Text>{' '}
                  <Text bold color={isAdvisor(a.type) ? 'magenta' : undefined}>{nameOf(a.type)}</Text>{' '}
                  <Text color="cyan">{short(a.model)}</Text>
                </Text>
                <Text dimColor>{a.status === 'running' ? 'running' : `${a.seconds ?? 0} s`}</Text>
              </Box>
              <Text>{a.task}</Text>
              <Text dimColor>
                context {kilo(a.ctx)} · output {kilo(a.out)} · {a.calls} tool calls
              </Text>
            </Box>
          ))}
        </Box>

        <Box flexDirection="column" borderStyle="round" borderColor="green" paddingX={1} marginTop={1}>
          <Box justifyContent="space-between">
            <Text color="green" bold>TOOLS</Text>
            <Text dimColor>total {total}</Text>
          </Box>
          {rows.length === 0 && <Text dimColor>no calls yet</Text>}
          {rows.map(([name, n]) => (
            <Text>
              {name.padEnd(14)}
              <Text color="green">{'█'.repeat(Math.max(1, Math.round((n / max) * 14)))}</Text> {n}
            </Text>
          ))}
        </Box>

        {usedSkills.length === 0 ? (
          <Box marginTop={1}>
            <Text dimColor>Skills: none loaded yet</Text>
          </Box>
        ) : (
          <Box flexDirection="column" borderStyle="round" borderColor="yellow" paddingX={1} marginTop={1}>
            <Box justifyContent="space-between">
              <Text color="yellow" bold>SKILLS</Text>
              <Text dimColor>{usedSkills.length} used</Text>
            </Box>
            {usedSkills.map(s => (
              <Box flexDirection="column">
                <Text>
                  <Text bold>{s.name}</Text> <Text dimColor>{s.count}×</Text>
                </Text>
                <Text dimColor>
                  {s.source} · by {s.by}
                </Text>
              </Box>
            ))}
          </Box>
        )}

        <Box flexDirection="column" borderStyle="round" borderColor="magenta" paddingX={1} marginTop={1}>
          <Text color="magenta" bold>ADVISOR PLAN AND VERDICT</Text>
          {rounds.length === 0 && <Text dimColor>no consultation yet</Text>}
          {rounds.slice(-2).map(v => {
            const first = v.verdict.split('\n')[0] ?? ''
            const isOk = first.trim().startsWith('OK')

            return (
              <Box flexDirection="column" marginTop={1}>
                <Text dimColor>
                  {v.at} · {v.prompt.replace(/\s+/g, ' ').slice(0, 220)}
                </Text>
                <Text bold color={v.verdict === '' ? undefined : isOk ? 'green' : 'red'}>
                  {v.verdict === '' ? 'checking …' : first}
                </Text>
                <Text>{v.verdict.split('\n').slice(1).join(' ').replace(/\s+/g, ' ').trim().slice(0, 360)}</Text>
              </Box>
            )
          })}
        </Box>

        <Box flexDirection="column" marginTop={1}>
          <Text bold>LOG</Text>
          {lines.length === 0 && <Text dimColor>empty</Text>}
          {lines.slice(-Math.max(4, (e.viewport?.rows ?? 30) - 24)).map(l => (
            <Text>
              <Text dimColor>{l.at}</Text> {l.who} <Text dimColor>{l.text}</Text>
            </Text>
          ))}
        </Box>
      </Box>
    )
  })
}
