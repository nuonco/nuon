import { useForm, useStore } from '@tanstack/react-form'
import { z } from 'zod'
import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import { FormRadioGroup } from '@/components/common/form/FormRadioGroup'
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
      onConfirm(value.mode, activeDeployments.length > 0)
    },
  })

  const selectedMode = useStore(form.store, (state) => state.values.mode)
  const modeLabel = selectedMode === 'continuous' ? 'Continuous' : 'Manual'
  const hasBlocking = activeDeployments.length > 0

  return (
    <Modal
      {...props}
      heading="Enter Reconcile mode?"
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
        <FormErrorBanner
          error={error}
          fallback="Unable to enter Reconcile mode."
        />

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

        <Text variant="subtext">
          Deployments and runbooks with deploy steps are paused while Reconcile
          mode is on. Action-only runbooks, stack workflows, and action
          workflows keep running.
        </Text>

        {hasBlocking ? (
          <div className="flex flex-col gap-2">
            <Text weight="strong">
              These runs will stop after their active step group:
            </Text>
            <ul aria-label="Runs to cancel" className="flex flex-col gap-2">
              {activeDeployments.map((run) => (
                <li
                  key={run.workflow_id}
                  className="flex items-center justify-between gap-3"
                >
                  <Text variant="subtext">{run.name || run.type}</Text>
                  <Status status={run.status} />
                </li>
              ))}
            </ul>
            <Text variant="subtext" theme="neutral">
              Cancelling does not undo changes already applied.
            </Text>
          </div>
        ) : null}

        {exemptRunbooks.length ? (
          <div className="flex flex-col gap-2">
            <Text weight="strong">
              These keep running because they only run actions:
            </Text>
            <ul
              aria-label="Runs that keep running"
              className="flex flex-col gap-2"
            >
              {exemptRunbooks.map((run) => (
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
        ) : null}
      </form>
    </Modal>
  )
}
