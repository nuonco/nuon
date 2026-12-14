import { useForm, useStore } from '@tanstack/react-form'
import { z } from 'zod'
import { Badge } from '@/components/common/Badge'
import { Banner } from '@/components/common/Banner'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { FormCheckbox } from '@/components/common/form/FormCheckbox'
import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import type { TAPIError, TInstallReconcileResource } from '@/types'
import { humanize } from '@/utils/string-utils'

const reconcileReviewSchema = z.object({ approveAll: z.boolean() })

export type TReconcileReviewValues = z.infer<typeof reconcileReviewSchema>

export interface IReconcileReview extends Omit<IModal, 'onSubmit'> {
  error?: TAPIError | null
  firstStage: boolean
  isPending: boolean
  onSubmit: (values: TReconcileReviewValues) => void
  resources: TInstallReconcileResource[]
  skipped: number
  stage: number
}

export const ReconcileReview = ({
  error,
  firstStage,
  isPending,
  onSubmit,
  resources,
  skipped,
  stage,
  ...props
}: IReconcileReview) => {
  const form = useForm({
    defaultValues: { approveAll: false } as TReconcileReviewValues,
    validators: { onChange: reconcileReviewSchema },
    onSubmit: ({ value }) => onSubmit(value),
  })
  const canSubmit = useStore(form.store, (s) => s.canSubmit)

  return (
    <Modal
      heading={
        <Text flex className="gap-4" variant="h3" weight="strong">
          <Icon variant="GraphIcon" size="24" />
          {firstStage ? 'Reconcile all' : `Reconcile from stage ${stage}`}
        </Text>
      }
      primaryActionTrigger={{
        children: isPending ? (
          <span className="flex items-center gap-2">
            <Icon variant="Loading" /> Starting reconcile
          </span>
        ) : (
          'Start reconcile'
        ),
        disabled: !canSubmit || isPending || !resources.length,
        onClick: () => form.handleSubmit(),
        variant: 'primary',
      }}
      size="lg"
      {...props}
    >
      <form
        noValidate
        onSubmit={(e) => e.preventDefault()}
        className="flex flex-col gap-6"
        data-testid="reconcile-review"
      >
        <FormErrorBanner error={error} fallback="Unable to start reconcile" />
        {!firstStage ? (
          <Banner theme="warn">
            Resources in earlier stages are left as they are. Resources in this
            scope may depend on values those stages would change.
          </Banner>
        ) : null}
        <div className="flex flex-col gap-1">
          <Text weight="strong">What will run</Text>
          <Text variant="subtext" theme="neutral">
            Each resource is checked again right before it runs. Resources that
            are already in sync by then are skipped, along with their hooks.
            {skipped
              ? ` The other ${skipped} ${skipped === 1 ? 'resource doesn’t' : 'resources don’t'} need changes now and won’t run.`
              : ''}
          </Text>
        </div>
        <ol className="flex flex-col divide-y border rounded-md">
          {resources.map((resource) => (
            <li
              key={resource.id}
              className="flex flex-col gap-2 px-3 py-2"
              data-testid="reconcile-review-resource"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="flex items-center gap-2 min-w-0">
                  <Text weight="strong" className="truncate">
                    {resource.name}
                  </Text>
                  <Badge size="sm" theme="neutral">
                    Stage {resource.stage}
                  </Badge>
                </span>
                <Text variant="subtext" theme="neutral">
                  {resource.kind === 'sandbox' ? 'Reprovision' : 'Deploy'}
                </Text>
              </div>
              {resource.hooks?.length ? (
                <div className="flex flex-wrap items-center gap-2">
                  <Text variant="subtext" theme="neutral">
                    Runs if deployment is needed:
                  </Text>
                  {resource.hooks.map((hook) => (
                    <Badge
                      key={`${hook.trigger}-${hook.name}`}
                      size="sm"
                      theme="neutral"
                    >
                      {hook.name} · {humanize(hook.trigger ?? '')}
                    </Badge>
                  ))}
                </div>
              ) : null}
            </li>
          ))}
        </ol>
        <form.Field name="approveAll">
          {(field) => (
            <FormCheckbox
              field={field}
              disabled={isPending}
              labelProps={{
                labelText:
                  'Approve all plans and continue without stopping for review',
              }}
            />
          )}
        </form.Field>
      </form>
    </Modal>
  )
}
