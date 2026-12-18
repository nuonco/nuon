import { useEffect, useRef, useState } from 'react'
import { useForm, useStore } from '@tanstack/react-form'
import { z } from 'zod'
import { Badge } from '@/components/common/Badge'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Card } from '@/components/common/Card'
import { Expand } from '@/components/common/Expand'
import { Icon, type TIconVariant } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { FormCheckbox } from '@/components/common/form/FormCheckbox'
import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import type { TAPIError, TInstallReconcileResource } from '@/types'
import { resourceHooksByTiming } from './reconcile-utils'

const reconcileReviewSchema = z.object({ approveAll: z.boolean() })

export type TReconcileReviewValues = z.infer<typeof reconcileReviewSchema>

export interface IReconcileReview {
  error?: TAPIError | null
  firstStage: boolean
  frozen?: TInstallReconcileResource[]
  isPending: boolean
  lastStage: number
  onClose: () => void
  onSubmit: (values: TReconcileReviewValues) => void
  resources: TInstallReconcileResource[]
  restart?: boolean
  skipped: number
  stage: number
}

export const ReconcileReview = ({
  error,
  firstStage,
  frozen = [],
  isPending,
  lastStage,
  onClose,
  onSubmit,
  resources,
  restart = false,
  skipped,
  stage,
}: IReconcileReview) => {
  const [confirmedScope, setConfirmedScope] = useState(firstStage)
  const headingRef = useRef<HTMLElement>(null)
  const bodyRef = useRef<HTMLDivElement>(null)
  const form = useForm({
    defaultValues: { approveAll: false } as TReconcileReviewValues,
    validators: { onChange: reconcileReviewSchema },
    onSubmit: ({ value }) => onSubmit(value),
  })
  const canSubmit = useStore(form.store, (s) => s.canSubmit)
  const approveAll = useStore(form.store, (s) => s.values.approveAll)

  useEffect(() => {
    if (bodyRef.current) bodyRef.current.scrollTop = 0
    if (
      typeof window !== 'undefined' &&
      typeof window.matchMedia === 'function' &&
      window.matchMedia('(width < 80rem)').matches
    ) {
      headingRef.current?.scrollIntoView({ block: 'start' })
    }
  }, [confirmedScope])

  const stageRange =
    stage === lastStage ? `stage ${stage}` : `stages ${stage}–${lastStage}`
  const hasPreHooks = resources.some(
    (item) => resourceHooksByTiming(item.hooks).pre.length > 0
  )

  return (
    <Card
      elevation="1"
      className="!p-4 !gap-4 min-w-0 xl:max-h-[46rem]"
      role="region"
      aria-label="Reconciliation review"
      data-testid="reconcile-review"
    >
      <header
        ref={headingRef}
        className="flex items-start justify-between gap-3 scroll-mt-20"
      >
        <div className="flex flex-col gap-1 min-w-0">
          <Text variant="h3" weight="strong">
            {restart
              ? `Restart from stage ${stage}?`
              : !confirmedScope
                ? `Reconcile from stage ${stage}?`
                : firstStage
                  ? 'Reconcile · all stages'
                  : `Reconcile · ${stageRange}`}
          </Text>
          <Text variant="subtext" theme="neutral">
            {resources.length}{' '}
            {resources.length === 1 ? 'resource' : 'resources'} · all drift
            types
          </Text>
        </div>
        <Button
          variant="icon"
          size="sm"
          aria-label="Close reconciliation review"
          onClick={onClose}
        >
          <Icon variant="XIcon" />
        </Button>
      </header>

      <div
        ref={bodyRef}
        className="flex flex-col gap-4 overflow-y-auto min-h-0 flex-1"
      >
        {restart ? (
          <Text variant="subtext" theme="neutral">
            The running reconcile stops after its current step group, then a new
            run starts from stage {stage} with the desired configuration and
            current inputs. Changes already applied stay in place.
          </Text>
        ) : null}
        {confirmedScope ? (
          <form
            id="reconcile-review-form"
            noValidate
            onSubmit={(e) => {
              e.preventDefault()
              void form.handleSubmit()
            }}
            className="flex flex-col gap-3"
          >
            <FormErrorBanner
              error={error}
              fallback="Unable to start reconcile"
            />
            <Text variant="subtext" theme="neutral">
              Each resource is checked right before it runs. Resources already
              in sync by then are skipped, along with their hooks.
              {skipped
                ? ` ${skipped} ${skipped === 1 ? 'resource doesn’t' : 'resources don’t'} need changes now and won’t run.`
                : ''}
            </Text>
            {frozen.length > 0 && (
              <Text variant="subtext">
                Skipped by freeze: {frozen.map((r) => r.name).join(', ')}.
              </Text>
            )}
            {resources
              .filter((r) => r.frozen_upstreams?.length)
              .map((r) => (
                <Text key={r.id} variant="subtext">
                  {r.name} uses current outputs from frozen resources:{' '}
                  {r.frozen_upstreams?.join(', ')}. Its plan may change after
                  unfreeze.
                </Text>
              ))}
            {hasPreHooks ? (
              <Banner theme="warn">
                <Text variant="subtext">
                  Deployment runs configured lifecycle actions when a resource
                  needs changes.
                </Text>
              </Banner>
            ) : null}
            <div className="divide-y border-y">
              {resources.map((item, index) => {
                const { pre, post } = resourceHooksByTiming(item.hooks)
                const hooksCount = pre.length + post.length
                const steps: {
                  label: string
                  icon: TIconVariant
                  action?: boolean
                }[] = [
                  ...pre.map((hook) => ({
                    label: `Pre-deploy · ${hook.name}`,
                    icon: 'TerminalWindowIcon' as const,
                    action: true,
                  })),
                  {
                    label: 'Generate deployment plan',
                    icon: 'FileTextIcon',
                  },
                  {
                    label: approveAll
                      ? 'Approve plan automatically'
                      : 'Review and approve plan',
                    icon: 'CheckCircleIcon',
                  },
                  {
                    label:
                      item.kind === 'sandbox'
                        ? 'Apply sandbox provisioning'
                        : 'Apply deployment',
                    icon: 'CloudArrowUpIcon',
                  },
                  ...post.map((hook) => ({
                    label: `Post-deploy · ${hook.name}`,
                    icon: 'TerminalWindowIcon' as const,
                    action: true,
                  })),
                ]

                return (
                  <Expand
                    key={item.id}
                    id={`reconcile-sequence-${item.id}`}
                    interactiveHeading
                    headerToggle
                    toggleLabel={`Toggle ${item.name} steps`}
                    headerClassName="!px-0 !py-3"
                    data-testid="reconcile-review-resource"
                    heading={
                      <span className="flex flex-1 items-center gap-3 text-left min-w-0">
                        <Badge>{index + 1}</Badge>
                        <span className="flex flex-col gap-0.5 min-w-0">
                          <Text
                            weight="strong"
                            family="mono"
                            nowrap
                            className="truncate"
                            title={item.name}
                          >
                            {item.name}
                          </Text>
                          <Text variant="subtext" theme="neutral">
                            Stage {item.stage} ·{' '}
                            {item.kind === 'sandbox' ? 'Reprovision' : 'Deploy'}
                            {hooksCount
                              ? ` · ${hooksCount} lifecycle ${hooksCount === 1 ? 'action' : 'actions'}`
                              : ''}
                          </Text>
                        </span>
                      </span>
                    }
                  >
                    <ol
                      aria-label={`Steps for ${item.name}`}
                      className="flex flex-col gap-3 ml-3 mb-3 pl-4 border-l"
                    >
                      {steps.map((entry, stepIndex) => (
                        <li key={stepIndex} className="flex items-start gap-3">
                          <Icon
                            variant={entry.icon}
                            className="shrink-0 mt-0.5"
                          />
                          <Text
                            variant="subtext"
                            className="break-words min-w-0"
                          >
                            {entry.label}
                          </Text>
                          {entry.action ? (
                            <Badge size="xs">Action</Badge>
                          ) : null}
                        </li>
                      ))}
                    </ol>
                  </Expand>
                )
              })}
            </div>
          </form>
        ) : (
          <>
            <Text>
              Reconcile {stageRange}:{' '}
              <Text as="span" family="mono">
                {resources.map((item) => item.name).join(', ')}
              </Text>
              . Earlier stages stay unchanged.
            </Text>
            <Banner theme="warn">
              <Text variant="subtext">
                Reconciling only part of the install can leave resources at
                different versions and make changes across your fleet harder to
                track.
              </Text>
            </Banner>
          </>
        )}
      </div>

      <footer className="border-t pt-4 flex flex-col gap-3 -mx-4 px-4">
        {confirmedScope ? (
          <form.Field name="approveAll">
            {(field) => (
              <FormCheckbox
                field={field}
                disabled={isPending}
                labelProps={{
                  labelText:
                    'Approve all plans and continue without stopping for review',
                  labelTextProps: { variant: 'subtext' },
                }}
              />
            )}
          </form.Field>
        ) : null}
        <div className="flex flex-wrap items-center justify-end gap-3">
          <Button disabled={isPending} onClick={onClose}>
            Cancel
          </Button>
          {confirmedScope ? (
            <Button
              variant="primary"
              disabled={!canSubmit || isPending || !resources.length}
              onClick={() => void form.handleSubmit()}
            >
              {isPending ? (
                <span className="flex items-center gap-2">
                  <Icon variant="Loading" />{' '}
                  {restart ? 'Requesting restart' : 'Starting reconcile'}
                </span>
              ) : restart ? (
                'Stop and restart'
              ) : (
                'Start reconcile'
              )}
            </Button>
          ) : (
            <Button variant="primary" onClick={() => setConfirmedScope(true)}>
              Review scope
            </Button>
          )}
        </div>
      </footer>
    </Card>
  )
}
