import type {
  TAppBranchInstallGroup,
  TAppBranchRun,
  TInstall,
  TInstallGroupRun,
  TInstallWorkflowStep,
} from '@/types'

const BASE = Date.UTC(2026, 0, 1)

export const isoAt = (seconds: number) =>
  new Date(BASE + seconds * 1000).toISOString()

export interface IStepSpec {
  status: string
  start?: number
  end?: number
  response?: 'approve' | 'auto-approve'
}

export interface IGroupSpec {
  group: TAppBranchInstallGroup
  installs: TInstall[]
  plan: IStepSpec
  deploy: IStepSpec
  runbooks?: IStepSpec
  statuses?: string[]
  startedAt?: number
  runs?: Array<IInstallRun | undefined>
}

export interface IInstallRun {
  start: number
  end?: number
  failed?: boolean
}

export interface IBranchRunFixture {
  run: TAppBranchRun
  steps: TInstallWorkflowStep[]
  groups: TAppBranchInstallGroup[]
  groupRuns: TInstallGroupRun[]
  installs: TInstall[]
  installWorkflows: Record<string, TInstallWorkflowStep[]>
  now: number
}

const REGIONS = ['us-east-1', 'us-west-2', 'eu-west-1']

const makeInstalls = (tier: string, count: number): TInstall[] =>
  Array.from(
    { length: count },
    (_, index) =>
      ({
        id: `inst-${tier}-${index + 1}`,
        name: `acme-${tier}-${String(index + 1).padStart(2, '0')}`,
        labels: { tier },
        aws_account: { region: REGIONS[index % REGIONS.length] },
      }) as TInstall
  )

const makeGroup = (
  overrides: Partial<TAppBranchInstallGroup> & { name: string; order: number }
): TAppBranchInstallGroup => ({
  id: `grp-${overrides.name}`,
  ...overrides,
})

const canary = makeGroup({
  name: 'canary',
  order: 1,
  max_parallel: 3,
  approval_option: 'approve-all',
  install_approval_option: 'approve-all',
  label_selector: { match_labels: { tier: 'canary' } },
})

const early = makeGroup({
  name: 'early',
  order: 2,
  max_parallel: 4,
  approval_option: 'prompt',
  install_approval_option: 'prompt',
  label_selector: { match_labels: { tier: 'early' } },
})

const general = makeGroup({
  name: 'general',
  order: 3,
  default: true,
  max_parallel: 10,
  approval_option: 'prompt',
  install_approval_option: 'prompt',
})

const canaryInstalls = makeInstalls('canary', 3)
const earlyInstalls = makeInstalls('early', 8)
const generalInstalls = makeInstalls('general', 40)

const expand = (counts: Record<string, number>) =>
  Object.entries(counts).flatMap(([status, count]) =>
    Array.from({ length: count }, () => status)
  )

const PRE_STEPS: Array<[string, number, number]> = [
  ['fetch commit', 0, 6],
  ['fetch app config', 6, 21],
  ['compute differences', 21, 35],
  ['building components and sandbox', 35, 180],
]

const makeStep = (
  idx: number,
  name: string,
  spec: IStepSpec,
  executionType: 'system' | 'approval' = 'system'
): TInstallWorkflowStep =>
  ({
    id: `step-${idx}`,
    idx,
    name,
    execution_type: executionType,
    status: { status: spec.status },
    started_at: spec.start === undefined ? undefined : isoAt(spec.start),
    finished_at: spec.end === undefined ? undefined : isoAt(spec.end),
    finished: spec.end !== undefined,
    execution_time:
      spec.start !== undefined && spec.end !== undefined
        ? (spec.end - spec.start) * 1e9
        : undefined,
    approval: spec.response
      ? { id: `apr-${idx}`, response: { type: spec.response } }
      : undefined,
  }) as TInstallWorkflowStep

const runbookStatus = (status: string) =>
  status === 'success' || status === 'in-progress' || status === 'error'
    ? status
    : undefined

const makeGroupRun = (spec: IGroupSpec): TInstallGroupRun => {
  const statuses = spec.statuses ?? []
  const withRunbooks = !!spec.runbooks
  const installs = statuses.map((status, index) => {
    const install = spec.installs[index]
    const runbooks = withRunbooks ? runbookStatus(status) : undefined
    return {
      install_id: install.id,
      status,
      phase: runbooks && status === 'in-progress' ? 'runbook' : 'deploy',
      workflow_id:
        status === 'queued' || status === 'pending'
          ? undefined
          : `wf-${install.id}`,
      runbooks: runbooks
        ? ['smoke-test', 'notify-support'].map((name) => ({
            runbook_id: `rb-${name}`,
            runbook_name: name,
            status: runbooks,
            workflow_id: `wf-${install.id}-${name}`,
          }))
        : undefined,
    }
  })
  const count = (status: string) =>
    statuses.filter((item) => item === status).length
  return {
    id: `igr-${spec.group.name}`,
    install_group_id: spec.group.id,
    install_group_name: spec.group.name,
    install_group: spec.group,
    status: { status: spec.deploy.status },
    started_at:
      spec.startedAt === undefined ? undefined : isoAt(spec.startedAt),
    total_installs: spec.installs.length,
    completed_installs: count('success'),
    failed_installs: count('error'),
    installs,
  } as TInstallGroupRun
}

const timed = (start: number, end: number, now: number): IStepSpec =>
  now < start
    ? { status: 'pending' }
    : now < end
      ? { status: 'in-progress', start }
      : { status: 'success', start, end }

const INSTALL_STEPS: Array<[string, number]> = [
  ['update app config', 6],
  ['runner healthy', 12],
  ['sync and plan api', 30],
  ['apply api', 60],
  ['sync and plan worker', 24],
  ['apply worker', 48],
]

const FAIL_INDEX = 3

const staticRuns = (spec: IGroupSpec, now: number) => {
  const origin = spec.startedAt ?? now
  let live = 0
  return (spec.statuses ?? []).map((status, index): IInstallRun | undefined => {
    const start = origin + index * 10
    if (status === 'success') return { start, end: start + 90 }
    if (status === 'error') return { start, end: start + 140, failed: true }
    if (status !== 'in-progress') return undefined
    live += 1
    return { start: Math.max(origin, now - 25 - live * 20) }
  })
}

const installWorkflow = (
  installId: string,
  run: IInstallRun,
  now: number
): TInstallWorkflowStep[] => {
  const planned = INSTALL_STEPS.slice(
    0,
    run.failed ? FAIL_INDEX + 1 : undefined
  ).reduce((sum, [, seconds]) => sum + seconds, 0)
  const scale = run.end === undefined ? 1 : (run.end - run.start) / planned
  const last = run.failed ? FAIL_INDEX : INSTALL_STEPS.length - 1
  let cursor = run.start
  return INSTALL_STEPS.map(([name, seconds], index) => {
    const id = `${installId}-step-${index + 1}`
    if (index > last) {
      return { ...makeStep(index + 1, name, { status: 'pending' }), id }
    }
    const start = cursor
    const end =
      index === last && run.end !== undefined
        ? run.end
        : Math.round((start + seconds * scale) * 1000) / 1000
    cursor = end
    const spec: IStepSpec =
      run.failed && index === last
        ? { status: 'error', start, end }
        : run.failed
          ? { status: 'success', start, end }
          : timed(start, end, now)
    return { ...makeStep(index + 1, name, spec), id }
  })
}

const build = (
  now: number,
  specs: IGroupSpec[],
  runStatus: string
): IBranchRunFixture => {
  const installWorkflows: Record<string, TInstallWorkflowStep[]> = {}
  specs.forEach((spec) => {
    const runs = spec.runs ?? staticRuns(spec, now)
    runs.forEach((run, index) => {
      const status = spec.statuses?.[index]
      const install = spec.installs[index]
      if (!run || !install?.id || status === 'queued' || status === 'pending') {
        return
      }
      installWorkflows[`wf-${install.id}`] = installWorkflow(
        install.id,
        run,
        now
      )
    })
  })
  const steps: TInstallWorkflowStep[] = []
  PRE_STEPS.forEach(([name, start, end]) => {
    steps.push(makeStep(steps.length + 1, name, timed(start, end, now)))
  })
  specs.forEach((spec) => {
    const name = spec.group.name
    steps.push(
      makeStep(
        steps.length + 1,
        `plan install group: ${name}`,
        spec.plan,
        'approval'
      ),
      makeStep(steps.length + 2, `deploy install group: ${name}`, spec.deploy)
    )
    if (spec.runbooks) {
      steps.push(
        makeStep(
          steps.length + 1,
          `run post-deploy runbooks: ${name}`,
          spec.runbooks
        )
      )
    }
  })

  return {
    run: {
      id: 'abr-1',
      run_type: 'git-run',
      status: runStatus,
      head_sha: '4f9c2ab',
      metadata: { trigger: 'push' },
      vcs_connection_commit: {
        sha: '4f9c2ab1d3e5f60718293a4b5c6d7e8f90a1b2c3',
        message: 'Bump api chart values',
        author_name: 'Avery Example',
      },
      started_at: isoAt(0),
    } as TAppBranchRun,
    steps,
    groups: specs.map((spec) => spec.group),
    groupRuns: specs.map(makeGroupRun),
    installs: specs.flatMap((spec) => spec.installs),
    installWorkflows,
    now,
  }
}

const doneCanary: IGroupSpec = {
  group: canary,
  installs: canaryInstalls,
  plan: { status: 'success', start: 180, end: 184, response: 'auto-approve' },
  deploy: { status: 'success', start: 184, end: 400 },
  statuses: expand({ success: 3 }),
  startedAt: 184,
}

const queuedGeneral: IGroupSpec = {
  group: general,
  installs: generalInstalls,
  plan: { status: 'pending' },
  deploy: { status: 'pending' },
}

export const rollingOut = (): IBranchRunFixture =>
  build(
    1500,
    [
      doneCanary,
      {
        group: early,
        installs: earlyInstalls,
        plan: { status: 'success', start: 400, end: 410, response: 'approve' },
        deploy: { status: 'in-progress', start: 410 },
        statuses: expand({ success: 4, 'in-progress': 3, queued: 1 }),
        startedAt: 410,
      },
      queuedGeneral,
    ],
    'in-progress'
  )

export const awaitingApproval = (): IBranchRunFixture =>
  build(
    900,
    [
      doneCanary,
      {
        group: early,
        installs: earlyInstalls,
        plan: { status: 'approval-awaiting', start: 400 },
        deploy: { status: 'pending' },
      },
      queuedGeneral,
    ],
    'in-progress'
  )

export const installFailed = (): IBranchRunFixture =>
  build(
    1300,
    [
      doneCanary,
      {
        group: early,
        installs: earlyInstalls,
        plan: { status: 'success', start: 400, end: 410, response: 'approve' },
        deploy: { status: 'error', start: 410, end: 1180 },
        statuses: expand({ success: 5, error: 1, queued: 2 }),
        startedAt: 410,
      },
      queuedGeneral,
    ],
    'error'
  )

export const postDeployRunbooks = (): IBranchRunFixture =>
  build(
    560,
    [
      {
        ...doneCanary,
        deploy: { status: 'success', start: 184, end: 300 },
        runbooks: { status: 'success', start: 300, end: 340 },
      },
      {
        group: early,
        installs: earlyInstalls,
        plan: { status: 'success', start: 340, end: 350, response: 'approve' },
        deploy: { status: 'success', start: 350, end: 520 },
        runbooks: { status: 'in-progress', start: 520 },
        statuses: expand({ success: 5, 'in-progress': 3 }),
        startedAt: 350,
      },
      { ...queuedGeneral, runbooks: { status: 'pending' } },
    ],
    'in-progress'
  )

interface IReplayGroup {
  group: TAppBranchInstallGroup
  installs: TInstall[]
  auto: boolean
  planStart: number
  planEnd: number
  deployEnd: number
  runs: Array<{ start: number; end: number }>
}

const APPROVAL_SECONDS = { auto: 4, human: 26 }

const scheduleRuns = (
  count: number,
  maxParallel: number,
  startAt: number,
  durations: number[]
) => {
  const slots = Array.from({ length: maxParallel }, () => startAt)
  return Array.from({ length: count }, (_, index) => {
    const slot = slots.indexOf(Math.min(...slots))
    const start = slots[slot]
    const end = start + durations[index % durations.length]
    slots[slot] = end
    return { start, end }
  })
}

const scheduleGroup = (
  group: TAppBranchInstallGroup,
  installs: TInstall[],
  planStart: number,
  auto: boolean,
  durations: number[]
): IReplayGroup => {
  const planEnd =
    planStart + (auto ? APPROVAL_SECONDS.auto : APPROVAL_SECONDS.human)
  const runs = scheduleRuns(
    installs.length,
    group.max_parallel ?? 1,
    planEnd,
    durations
  )
  return {
    group,
    installs,
    auto,
    planStart,
    planEnd,
    deployEnd: Math.max(...runs.map((run) => run.end)),
    runs,
  }
}

const REPLAY_GROUPS = (() => {
  const first = scheduleGroup(
    canary,
    canaryInstalls,
    180,
    true,
    [120, 170, 216]
  )
  const second = scheduleGroup(
    early,
    earlyInstalls,
    first.deployEnd,
    false,
    [190, 230, 250, 280, 170, 210, 260, 200]
  )
  const third = scheduleGroup(
    general,
    generalInstalls,
    second.deployEnd,
    false,
    [150, 190, 230, 170, 210, 260, 180, 220, 200, 240]
  )
  return [first, second, third]
})()

export const replayEnd = Math.max(
  ...REPLAY_GROUPS.map((entry) => entry.deployEnd)
)

const installStatusAt = (run: { start: number; end: number }, now: number) =>
  now < run.start ? 'queued' : now < run.end ? 'in-progress' : 'success'

export const replayAt = (now: number): IBranchRunFixture =>
  build(
    now,
    REPLAY_GROUPS.map((entry) => {
      const planned = now >= entry.planStart
      const approved = now >= entry.planEnd
      const deployStart = entry.planEnd
      return {
        group: entry.group,
        installs: entry.installs,
        plan: !planned
          ? { status: 'pending' }
          : !approved
            ? {
                status: entry.auto ? 'in-progress' : 'approval-awaiting',
                start: entry.planStart,
              }
            : {
                status: 'success',
                start: entry.planStart,
                end: entry.planEnd,
                response: entry.auto ? 'auto-approve' : 'approve',
              },
        deploy: timed(deployStart, entry.deployEnd, now),
        statuses:
          now >= deployStart
            ? entry.runs.map((run) => installStatusAt(run, now))
            : undefined,
        runs: entry.runs,
        startedAt: now >= deployStart ? deployStart : undefined,
      }
    }),
    now >= replayEnd ? 'success' : 'in-progress'
  )
