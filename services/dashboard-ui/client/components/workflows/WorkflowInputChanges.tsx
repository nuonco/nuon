import { useMemo } from 'react'
import { ClickToCopy } from '@/components/common/ClickToCopy'
import { EmptyState } from '@/components/common/EmptyState'
import { LabeledValue } from '@/components/common/LabeledValue'
import { PropertyGrid } from '@/components/common/PropertyGrid'
import { Text } from '@/components/common/Text'
import { InputValue } from '@/components/installs/management/InputValue'
import {
  getComponentOverrideKind,
  getInputDisplayName,
  type TComponentOverrideKind,
} from '@/utils/install-utils'
import type { TStepChangeCounts, TStepChangeSummary, TWorkflow } from '@/types'

type TChangedInput = {
  name: string
  rawName: string
  kind: TComponentOverrideKind | null
  old: string
  new: string
}

const inputCounts = (oldValue: string, newValue: string): TStepChangeCounts => {
  const created = oldValue === '(empty)' && newValue !== '(empty)'
  const removed = oldValue !== '(empty)' && newValue === '(empty)'
  return {
    create: created ? 1 : 0,
    update: !created && !removed ? 1 : 0,
    delete: removed ? 1 : 0,
    replace: 0,
    noop: 0,
  }
}

export const inputChangeSummaries = (
  workflow?: TWorkflow
): TStepChangeSummary[] => {
  const changes = parseWorkflowInputChanges(workflow)
  if (!changes.length) return []

  const counts = changes.reduce<TStepChangeCounts>(
    (total, change) => {
      const next = inputCounts(change.old, change.new)
      return {
        create: total.create + next.create,
        update: total.update + next.update,
        delete: total.delete + next.delete,
        replace: 0,
        noop: 0,
      }
    },
    { create: 0, update: 0, delete: 0, replace: 0, noop: 0 }
  )

  return [
    {
      stepId: 'install-inputs',
      stepName: 'Install inputs',
      planType: 'install_input',
      status: 'applied',
      counts,
      countsState: 'ok',
      hasDetail: true,
    },
  ]
}

export const parseWorkflowInputChanges = (
  workflow?: TWorkflow
): TChangedInput[] => {
  if (!workflow?.metadata?.changed_input_values) {
    return []
  }

  try {
    const parsed = JSON.parse(workflow.metadata.changed_input_values) as Record<
      string,
      { old?: string; new?: string }
    >
    return Object.entries(parsed).map(([name, values]) => ({
      name: getInputDisplayName(name),
      rawName: name,
      kind: getComponentOverrideKind(name),
      old: values.old || '(empty)',
      new: values.new || '(empty)',
    }))
  } catch {
    return []
  }
}

const StructuredValue = ({ name, value }: { name: string; value: string }) => {
  if (value === '(empty)') {
    return (
      <Text variant="subtext" family="mono" theme="neutral">
        (empty)
      </Text>
    )
  }

  return <InputValue name={name} value={value} />
}

const StructuredInputChange = ({ change }: { change: TChangedInput }) => (
  <div className="flex flex-col gap-3">
    <Text variant="subtext" weight="strong" family="mono">
      {change.name}
    </Text>
    <div className="flex min-w-0 flex-col gap-4">
      <LabeledValue label="Previous value" className="min-w-0">
        <StructuredValue name={change.rawName} value={change.old} />
      </LabeledValue>
      <LabeledValue label="New value" className="min-w-0">
        <StructuredValue name={change.rawName} value={change.new} />
      </LabeledValue>
    </div>
  </div>
)

export const WorkflowInputChanges = ({
  divider = false,
  workflow,
  empty = false,
}: {
  divider?: boolean
  workflow: TWorkflow
  empty?: boolean
}) => {
  const changes = useMemo(() => parseWorkflowInputChanges(workflow), [workflow])

  if (!changes.length) {
    return empty ? (
      <EmptyState
        variant="table"
        emptyTitle="No input changes"
        emptyMessage="This input update has no recorded value changes."
      />
    ) : null
  }

  const scalars = changes.filter((change) => !change.kind)
  const structured = changes.filter((change) => change.kind)

  const content = (
    <div className="flex flex-col gap-4">
      {scalars.length ? (
        <PropertyGrid
          values={scalars}
          columns={[
            { key: 'name', header: 'Input' },
            {
              key: 'old',
              header: 'Previous value',
              render: (value) => (
                <ClickToCopy>
                  <Text
                    className="line-through"
                    variant="subtext"
                    theme="error"
                    family="mono"
                  >
                    {String(value)}
                  </Text>
                </ClickToCopy>
              ),
            },
            {
              key: 'new',
              header: 'New value',
              render: (value) => (
                <ClickToCopy className="self-start">
                  <Text variant="subtext" theme="success" family="mono">
                    {String(value)}
                  </Text>
                </ClickToCopy>
              ),
            },
          ]}
          gridTemplate="auto 1fr 1fr"
        />
      ) : null}
      {structured.map((change) => (
        <StructuredInputChange key={change.rawName} change={change} />
      ))}
    </div>
  )

  return divider ? (
    <>
      <hr className="-mx-4" />
      {content}
    </>
  ) : (
    content
  )
}
