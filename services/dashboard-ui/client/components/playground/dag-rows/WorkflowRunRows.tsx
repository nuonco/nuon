import { useState } from 'react'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import {
  DagRows,
  formatSpan,
  type IDagColumn,
  type IDagRowNode,
  type TDagState,
} from './DagRows'
import { Replay } from './Replay'
import {
  finishedAt,
  scenarioTotal,
  stepBarAt,
  stepStateAt,
  workflowSteps,
  type TWorkflowVariant,
} from './workflow-scenario'

const STATE_STATUS: Record<TDagState, { status: string; text: string }> = {
  pending: { status: 'pending', text: 'Pending' },
  running: { status: 'in-progress', text: 'In progress' },
  waiting: { status: 'approval-awaiting', text: 'Awaiting approval' },
  done: { status: 'success', text: 'Success' },
  failed: { status: 'error', text: 'Error' },
  skipped: { status: 'noop', text: 'Skipped' },
}

const COLUMNS: IDagColumn[] = [
  { id: 'status', header: 'Status', width: '150px' },
  { id: 'span', header: 'Span', width: '64px', align: 'right' },
]

export interface IWorkflowRunRows {
  variant?: TWorkflowVariant
  at?: number
  initialSelectedId?: string
}

export const WorkflowRunRows = ({
  variant = 'provision',
  at,
  initialSelectedId,
}: IWorkflowRunRows) => {
  const [selectedId, setSelectedId] = useState(initialSelectedId)
  const t = at ?? finishedAt(variant)

  const nodes: IDagRowNode[] = workflowSteps(variant).map((step) => {
    const state = stepStateAt(step, t)
    const { status, text } = STATE_STATUS[state]
    const elapsed =
      state === 'pending'
        ? '—'
        : formatSpan(Math.min(step.end ?? t, t) - step.start)
    return {
      id: step.id,
      parents: step.parents,
      state,
      bar: stepBarAt(step, t),
      label: (
        <Text variant="subtext" weight="strong">
          {step.name}
        </Text>
      ),
      cells: {
        status: <Status status={status}>{text}</Status>,
        span: (
          <Text variant="subtext" family="mono" theme="neutral">
            {elapsed}
          </Text>
        ),
      },
    }
  })

  return (
    <DagRows
      nodes={nodes}
      columns={COLUMNS}
      selectedId={selectedId}
      onSelect={setSelectedId}
      timeline={{ total: scenarioTotal, now: t }}
    />
  )
}

export const WorkflowReplay = ({
  variant = 'provision',
}: {
  variant?: TWorkflowVariant
}) => (
  <Replay end={finishedAt(variant)}>
    {(t) => <WorkflowRunRows variant={variant} at={t} />}
  </Replay>
)
