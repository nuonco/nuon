import { useForm, useStore } from '@tanstack/react-form'
import { z } from 'zod'
import { Banner } from '@/components/common/Banner'
import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import { FormRadioGroup } from '@/components/common/form/FormRadioGroup'
import { Icon } from '@/components/common/Icon'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import type { TAPIError, TInstallReconcileWorkflowRef } from '@/types'

export type TEnterReconcileModeKind = 'manual' | 'continuous'

const enterModeSchema = z.object({
  mode: z.enum(['manual', 'continuous']),
})

export interface IEnterReconcileModeModal
  extends Omit<IModal, 'heading' | 'children'> {
  activeDeployments?: TInstallReconcileWorkflowRef[]
  exemptRunbooks?: TInstallReconcileWorkflowRef[]
  error?: TAPIError | null
  initialMode?: TEnterReconcileModeKind
  isSubmitting?: boolean
  onConfirm: (mode: TEnterReconcileModeKind, cancelActive: boolean) => void
}

const MODE_OPTIONS = [
  {
    value: 'manual',
    label: 'Manual',
    description:
      'Keeps live drift updated when configuration, inputs, or cloud state change. You choose a stage, review what will run, and approve plans.',
  },
  {
    value: 'continuous',
    label: 'Continuous',
    description:
      'Reconciles automatically when app branch runs, install inputs, upstream outputs, or state drift change. Plans approve automatically when policies pass. Resources that keep drifting are paused and flagged.',
  },
]

const RunGroup = ({
  heading,
  description,
  runs,
}: {
  heading: string
  description?: string
  runs: TInstallReconcileWorkflowRef[]
}) => (
  <div className="flex flex-col gap-2">
    <div className="flex flex-col gap-0.5">
      <Text weight="strong">{heading}</Text>
      {description ? (
        <Text variant="subtext" theme="neutral">
          {description}
        </Text>
      ) : null}
    </div>
    <ul aria-label={heading} className="flex flex-col gap-2">
      {runs.map((run) => (
        <li
          key={run.workflow_id}
          className="flex items-center justify-between gap-3"
        >
          <Text variant="subtext">{run.name || run.type}</Text>
          <Status status={run.status} />
        </li>
      ))}
    </ul>
  </div>
)

export const EnterReconcileModeModal = ({
  activeDeployments = [],
  exemptRunbooks = [],
  error,
  initialMode = 'manual',
  isSubmitting = false,
  onConfirm,
  ...props
}: IEnterReconcileModeModal) => {
  const form = useForm({
    defaultValues: { mode: initialMode as TEnterReconcileModeKind },
    validators: { onChange: enterModeSchema },
    onSubmit: ({ value }) => {
      if (!isSubmitting) onConfirm(value.mode, activeDeployments.length > 0)
    },
  })

  const selectedMode = useStore(form.store, (state) => state.values.mode)
  const modeLabel = selectedMode === 'continuous' ? 'continuous' : 'manual'
  const hasBlocking = activeDeployments.length > 0
  const stoppedRuns = activeDeployments.filter(
    (run) => run.status === 'failed-pending-retry'
  )
  const runningRuns = activeDeployments.filter(
    (run) => run.status !== 'failed-pending-retry'
  )

  return (
    <Modal
      {...props}
      heading={
        hasBlocking ? (
          <Text
            flex
            className="gap-4"
            variant="h3"
            weight="strong"
            theme="error"
          >
            <Icon variant="WarningIcon" size="24" />
            Cancel active runs and enable reconcile mode?
          </Text>
        ) : (
          'Enable reconcile mode'
        )
      }
      primaryActionTrigger={{
        children: hasBlocking
          ? `Cancel ${activeDeployments.length} ${activeDeployments.length === 1 ? 'run' : 'runs'} and start ${modeLabel}`
          : `Start ${modeLabel}`,
        variant: hasBlocking ? 'danger' : 'primary',
        disabled: isSubmitting,
        onClick: () => void form.handleSubmit(),
      }}
    >
      <form
        className="flex flex-col gap-4"
        onSubmit={(event) => {
          event.preventDefault()
          void form.handleSubmit()
        }}
      >
        <Text>
          Deployments and runbooks with deploy steps pause while reconcile mode
          is on. Action-only runbooks, stack workflows, and action workflows
          keep running.
        </Text>

        <FormErrorBanner error={error} fallback="Enter reconcile mode failed" />

        <form.Field name="mode">
          {(field) => (
            <FormRadioGroup
              field={field}
              label="Choose how to reconcile"
              options={MODE_OPTIONS}
              disabled={isSubmitting}
              optionsClassName="gap-2"
            />
          )}
        </form.Field>

        {runningRuns.length ? (
          <RunGroup
            heading="Running"
            description="Stops after the current step group."
            runs={runningRuns}
          />
        ) : null}

        {stoppedRuns.length ? (
          <RunGroup
            heading="Stopped after a failure"
            description="Nothing is mid-apply. These runs will be canceled."
            runs={stoppedRuns}
          />
        ) : null}

        {hasBlocking ? (
          <Banner theme="warn">
            <Text variant="subtext">
              <strong>Warning:</strong> Canceling does not undo changes already
              applied.
            </Text>
          </Banner>
        ) : null}

        {exemptRunbooks.length ? (
          <RunGroup
            heading="Runs that keep running"
            description="Action-only runbooks are unaffected by reconcile mode."
            runs={exemptRunbooks}
          />
        ) : null}
      </form>
    </Modal>
  )
}
