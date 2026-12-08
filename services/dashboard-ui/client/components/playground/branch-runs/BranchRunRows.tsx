import { useState } from 'react'
import {
  deployStepForGroup,
  planStepForGroup,
  pluralize,
} from '@/components/branches/BranchOverview/rollout-stages'
import { installRolloutDetail } from '@/components/branches/BranchOverview/use-rollout-groups'
import { installGroupApprovalLabel } from '@/components/branches/install-group-approval'
import {
  getStepDisplayStatus,
  stepStatusCategory,
  type TStepStatusCategory,
} from '@/components/branches/shared/step-status'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import type {
  TAppBranchInstallGroup,
  TInstall,
  TInstallGroupRun,
  TInstallGroupRunInstall,
  TInstallWorkflowStep,
} from '@/types'
import {
  DagRows,
  formatSpan,
  type IDagColumn,
  type IDagRowNode,
  type TDagState,
} from '../dag-rows/DagRows'
import { Replay } from '../dag-rows/Replay'
import {
  replayAt,
  replayEnd,
  type IBranchRunFixture,
} from './branch-run-fixtures'

const RUNBOOK_STEP = /^run post-deploy runbooks:\s*(.+)$/i
const GROUP_STEP = /^(?:plan|deploy) install group:|^run post-deploy runbooks:/i

const STATE: Record<TStepStatusCategory, TDagState> = {
  success: 'done',
  error: 'failed',
  active: 'running',
  awaiting: 'waiting',
  pending: 'pending',
}

const INSTALL_ORDER: TStepStatusCategory[] = [
  'error',
  'active',
  'awaiting',
  'success',
  'pending',
]

const CATEGORY_LABEL: Record<TStepStatusCategory, string> = {
  error: 'failed',
  active: 'in progress',
  awaiting: 'awaiting approval',
  success: 'updated',
  pending: 'queued',
}

const COLUMNS: IDagColumn[] = [
  { id: 'status', header: 'Status', width: '200px' },
  { id: 'region', header: 'Region', width: '96px' },
  { id: 'detail', header: 'Detail', width: 'minmax(180px,1.2fr)' },
  { id: 'span', header: 'Span', width: '64px', align: 'right' },
]

const stateOf = (status: string): TDagState =>
  status.endsWith('skipped') || status === 'noop'
    ? 'skipped'
    : STATE[stepStatusCategory(status)]

const regionOf = (install?: TInstall) =>
  install?.aws_account?.region ||
  install?.gcp_account?.region ||
  install?.azure_account?.location

const runbookStepForGroup = (
  steps: TInstallWorkflowStep[],
  groupName: string
) =>
  steps.find(
    (step) =>
      step.name?.match(RUNBOOK_STEP)?.[1]?.trim().toLowerCase() ===
      groupName.toLowerCase()
  )

const Detail = ({ children }: { children?: string }) =>
  children ? (
    <Text variant="subtext" theme="neutral">
      {children}
    </Text>
  ) : null

const Dash = () => (
  <Text variant="subtext" theme="neutral">
    —
  </Text>
)

interface ITiming {
  base: number
  now: number
}

const seconds = (iso: string | undefined, base: number) =>
  iso ? (Date.parse(iso) - base) / 1000 : undefined

const stepNode = (
  step: TInstallWorkflowStep,
  parents: string[],
  timing: ITiming,
  detail?: string
): IDagRowNode => {
  const status = getStepDisplayStatus(step)
  const start = seconds(step.started_at, timing.base)
  const end = seconds(step.finished_at, timing.base)
  return {
    id: step.id ?? step.name ?? '',
    parents,
    state: stateOf(status),
    bar: start === undefined ? undefined : { start, end },
    label: (
      <Text variant="subtext" weight="strong">
        {step.name}
      </Text>
    ),
    cells: {
      status: <Status status={status} />,
      detail: <Detail>{detail}</Detail>,
      span:
        start === undefined ? (
          <Dash />
        ) : (
          <Text variant="subtext" family="mono" theme="neutral">
            {formatSpan((end ?? timing.now) - start)}
          </Text>
        ),
    },
  }
}

const rankOf = (install: TInstallGroupRunInstall) =>
  INSTALL_ORDER.indexOf(stepStatusCategory(install.status))

const aggregateState = (statuses: string[]): TDagState => {
  const categories = statuses.map(stepStatusCategory)
  if (categories.includes('error')) return 'failed'
  if (categories.includes('active')) return 'running'
  if (categories.includes('awaiting')) return 'waiting'
  return categories.every((category) => category === 'success')
    ? 'done'
    : 'pending'
}

const tally = (statuses: string[]) =>
  INSTALL_ORDER.map((category) => ({
    category,
    count: statuses.filter((status) => stepStatusCategory(status) === category)
      .length,
  }))
    .filter(({ count }) => count > 0)
    .map(({ category, count }) => `${count} ${CATEGORY_LABEL[category]}`)
    .join(' · ')

const workflowWindow = (steps: TInstallWorkflowStep[], base: number) => {
  const started = steps
    .map((step) => seconds(step.started_at, base))
    .filter((value): value is number => value !== undefined)
  const finished = steps
    .map((step) => seconds(step.finished_at, base))
    .filter((value): value is number => value !== undefined)
  return {
    start: started.length ? Math.min(...started) : undefined,
    end: finished.length ? Math.max(...finished) : undefined,
  }
}

const installNodes = ({
  group,
  groupRun,
  deployId,
  installsById,
  workflows,
  expandedId,
  timing,
  maxRows,
}: {
  group: TAppBranchInstallGroup
  groupRun?: TInstallGroupRun
  deployId: string
  installsById: Record<string, TInstall>
  workflows: Record<string, TInstallWorkflowStep[]>
  expandedId?: string
  timing: ITiming
  maxRows: number
}): { nodes: IDagRowNode[]; tails: string[] } => {
  const entries = [...(groupRun?.installs ?? [])].sort(
    (a, b) => rankOf(a) - rankOf(b)
  )
  const stack = group.id ?? group.name ?? 'group'
  const rowId = (entry: TInstallGroupRunInstall) =>
    `${stack}:${entry.install_id ?? ''}`
  const shown = new Set(entries.slice(0, maxRows))
  const visible = entries.filter(
    (entry) => shown.has(entry) || expandedId === rowId(entry)
  )
  const nodes: IDagRowNode[] = []
  const tails: string[] = []
  visible.forEach((entry) => {
    const id = entry.install_id ?? ''
    const status = entry.status || 'pending'
    const steps = entry.workflow_id ? workflows[entry.workflow_id] : undefined
    const open = !!steps && expandedId === rowId(entry)
    const { start, end } = workflowWindow(steps ?? [], timing.base)
    const terminal = ['success', 'error'].includes(stepStatusCategory(status))
    const finish = terminal ? end : undefined
    nodes.push({
      id: rowId(entry),
      parents: [deployId],
      stack,
      state: stateOf(status),
      expandable: !!steps,
      expanded: open,
      bar: start === undefined ? undefined : { start, end: finish },
      label: (
        <Text variant="subtext" family="mono">
          {installsById[id]?.name ?? id}
        </Text>
      ),
      cells: {
        status: <Status status={status} />,
        region: <Detail>{regionOf(installsById[id])}</Detail>,
        detail: <Detail>{installRolloutDetail(entry)}</Detail>,
        span:
          start === undefined ? (
            <Dash />
          ) : (
            <Text variant="subtext" family="mono" theme="neutral">
              {formatSpan((finish ?? timing.now) - start)}
            </Text>
          ),
      },
    })
    tails.push(rowId(entry))
    if (open) {
      let previous = rowId(entry)
      steps.forEach((step) => {
        const child = stepNode(step, [previous], timing)
        nodes.push({
          ...child,
          branch: true,
          label: (
            <span className="pl-3">
              <Text variant="subtext" theme="neutral">
                {step.name}
              </Text>
            </span>
          ),
        })
        previous = child.id
      })
    }
  })

  const queued = Math.max((groupRun?.total_installs ?? 0) - entries.length, 0)
  const hidden = [
    ...entries
      .filter((entry) => !visible.includes(entry))
      .map((entry) => entry.status || 'pending'),
    ...Array.from({ length: queued }, () => 'pending'),
  ]
  if (hidden.length > 0) {
    nodes.push({
      id: `${stack}:rest`,
      parents: [deployId],
      stack,
      state: aggregateState(hidden),
      label: (
        <Text variant="subtext" theme="neutral">
          {tails.length > 0
            ? `${hidden.length} more installs`
            : pluralize(hidden.length, 'install')}
        </Text>
      ),
      cells: {
        status: (
          <Text variant="subtext" theme="neutral">
            {tally(hidden)}
          </Text>
        ),
        span: <Dash />,
      },
    })
    tails.push(`${stack}:rest`)
  }
  return { nodes, tails }
}

export const buildBranchRunNodes = (
  fixture: IBranchRunFixture,
  maxInstallRows: number,
  expandedId?: string
) => {
  const { run, steps, groups, groupRuns, installs, installWorkflows } = fixture
  const base = Date.parse(run.started_at ?? '')
  const timing: ITiming = { base, now: fixture.now }
  const installsById = Object.fromEntries(
    installs.map((install) => [install.id ?? '', install])
  )
  const ordered = [...steps].sort((a, b) => (a.idx ?? 0) - (b.idx ?? 0))
  const commit = run.vcs_connection_commit
  const commitDetail = commit?.sha
    ? [commit.sha.slice(0, 7), commit.message?.split('\n')[0]]
        .filter(Boolean)
        .join(' · ')
    : undefined

  const nodes: IDagRowNode[] = []
  let tail: string[] = []
  for (const step of ordered.filter(
    (item) => !GROUP_STEP.test(item.name ?? '')
  )) {
    const node = stepNode(
      step,
      tail,
      timing,
      step.name === 'fetch commit' ? commitDetail : undefined
    )
    nodes.push(node)
    tail = [node.id]
  }

  const sortedGroups = [...groups].sort(
    (a, b) => (a.order ?? 0) - (b.order ?? 0)
  )
  for (const group of sortedGroups) {
    const name = group.name ?? ''
    const groupRun = groupRuns.find(
      (item) => item.install_group_id === group.id
    )
    const plan = planStepForGroup(ordered, name)
    const deploy = deployStepForGroup(ordered, name)
    const runbooks = runbookStepForGroup(ordered, name)

    if (plan) {
      const node = stepNode(
        plan,
        tail,
        timing,
        installGroupApprovalLabel(group)
      )
      nodes.push(node)
      tail = [node.id]
    }
    if (deploy) {
      const total = groupRun?.total_installs ?? 0
      const pace = [
        total ? pluralize(total, 'install') : undefined,
        group.max_parallel != null
          ? `Up to ${group.max_parallel} at a time`
          : undefined,
      ]
        .filter(Boolean)
        .join(' · ')
      const node = stepNode(deploy, tail, timing, pace)
      nodes.push(node)
      const children = installNodes({
        group,
        groupRun,
        deployId: node.id,
        installsById,
        workflows: installWorkflows,
        expandedId,
        timing,
        maxRows: maxInstallRows,
      })
      nodes.push(...children.nodes)
      tail = children.tails.length ? children.tails : [node.id]
    }
    if (runbooks) {
      const node = stepNode(runbooks, tail, timing)
      nodes.push(node)
      tail = [node.id]
    }
  }

  const finishes = ordered
    .map((step) => seconds(step.finished_at, base))
    .filter((value): value is number => value !== undefined)
  return { nodes, total: Math.max(fixture.now, ...finishes) }
}

export interface IBranchRunRows {
  fixture: IBranchRunFixture
  initialSelectedId?: string
  initialExpandedId?: string
  maxInstallRows?: number
  timelineTotal?: number
}

export const BranchRunRows = ({
  fixture,
  initialSelectedId,
  initialExpandedId,
  maxInstallRows = 6,
  timelineTotal,
}: IBranchRunRows) => {
  const [selectedId, setSelectedId] = useState(initialSelectedId)
  const [expandedId, setExpandedId] = useState(initialExpandedId)
  const { nodes, total } = buildBranchRunNodes(
    fixture,
    maxInstallRows,
    expandedId
  )

  const select = (id: string) => {
    setSelectedId(id)
    if (!nodes.find((node) => node.id === id)?.expandable) return
    setExpandedId((current) => (current === id ? undefined : id))
  }

  return (
    <DagRows
      nodes={nodes}
      columns={COLUMNS}
      selectedId={selectedId}
      onSelect={select}
      timeline={{ total: timelineTotal ?? total, now: fixture.now }}
    />
  )
}

export const BranchRunReplay = ({
  maxInstallRows,
}: Pick<IBranchRunRows, 'maxInstallRows'>) => (
  <Replay end={replayEnd} speed={80}>
    {(t) => (
      <BranchRunRows
        fixture={replayAt(t)}
        maxInstallRows={maxInstallRows}
        timelineTotal={replayEnd}
      />
    )}
  </Replay>
)
