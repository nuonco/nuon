import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { useSearchParams } from 'react-router'
import { APPROVAL_BANNER_COPY } from '@/components/approvals/ApprovalBanner'
import { ApprovePlanButton } from '@/components/approvals/ApprovePlan'
import { DenyPlanButton } from '@/components/approvals/DenyPlan'
import { Badge } from '@/components/common/Badge'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Duration } from '@/components/common/Duration'
import { EmptyState } from '@/components/common/EmptyState'
import { Icon } from '@/components/common/Icon'
import { Loading } from '@/components/common/Loading'
import { Status } from '@/components/common/Status'
import { Dropdown } from '@/components/common/Dropdown'
import { Menu } from '@/components/common/Menu'
import { Time } from '@/components/common/Time'
import { Text } from '@/components/common/Text'
import { ToggleButton } from '@/components/common/ToggleButton'
import { Panel } from '@/components/surfaces/Panel'
import { useSurfaces } from '@/hooks/use-surfaces'
import { SSELogs } from '@/components/log-stream/SSELogs'
import { Tooltip } from '@/components/common/Tooltip'
import { RetryStepButton } from '@/components/workflows/step-details/RetryStep'
import { SkipStepButton } from '@/components/workflows/step-details/SkipStep'
import { RunningClock } from '@/components/workflows/RunningClock'
import { useStepLogStreamId } from './use-step-log-stream'
import {
  LogStreamContext,
  LogStreamProvider,
} from '@/providers/log-stream-provider'
import { LogViewerProvider } from '@/providers/log-viewer-provider'
import { useLogStreamData } from '@/hooks/use-logs'
import { resolveLogSortDirection } from '@/lib/log-preferences'
import {
  DashboardPreferencesContext,
  DEFAULT_LOG_SORT,
} from '@/providers/dashboard-preferences-provider'
import type { TOTELLog, TWorkflowStep } from '@/types'
import { cn } from '@/utils/classnames'
import type { ILiveAttempt } from './live-attempt'
import { StepBanner } from '@/components/workflows/step-details/StepBanner'
import { Disclosure } from '@/components/diffs/Disclosure'
import { StepButtons } from '@/components/workflows/step-details/StepButtons'
import { PolicyViolationsTooltip } from '@/components/workflows/step-details/PolicyCountsBadge'
import { StepDetailsBody } from './StepDetailsBody'
import { isExpandable, liveStepKind, type TLiveStepKind } from './step-kind'
import { planStepFor, StepTooltipContent, stepStatusLabel } from './StepTooltip'
import {
  getAutoApprovedBadge,
  getPolicyViolationCounts,
  getStepBanner,
  getWorkflowStepTitle,
} from '@/utils/workflow-utils'

const CURRENT_STATUSES = new Set([
  'in-progress',
  'approval-awaiting',
  'approval-denied',
  'failed-pending-retry',
  'error',
])

const PLAN_PANEL_ID = 'live-plan-panel'

type TLiveLayout = 'rail' | 'steps'

const HEIGHT_MS = 250

const LIVE_STATUSES = new Set(['in-progress', 'approval-awaiting'])

const NOT_STARTED_STATUSES = new Set(['pending', 'not-attempted'])

const PENDING_COPY: Record<TLiveStepKind, string> = {
  logs: 'Logs appear once an earlier step finishes.',
  details: 'Details appear once an earlier step finishes.',
  summary: 'This step runs once an earlier step finishes.',
}

const emptyCopy = (status: string, kind: TLiveStepKind) =>
  status === 'not-attempted'
    ? { title: 'Not attempted', message: 'This step did not run.' }
    : { title: 'Waiting to start', message: PENDING_COPY[kind] }

const SUMMARY_COPY: Record<string, string> = {
  'in-progress':
    "This step doesn't write logs. The workflow moves on when it finishes.",
  success: "This step finished. It doesn't write logs or details.",
}

export interface ILiveView {
  readOnly?: boolean
  steps: TWorkflowStep[]
  generating?: boolean
  logs?: Record<string, TOTELLog[]>
  attempts?: Record<string, ILiveAttempt[]>
  autoApprove?: boolean
  onApprove?: () => void
  onDeny?: () => void
  onRetry?: () => void
  onSkip?: () => void
  onViewPlan?: (step: TWorkflowStep) => void
  renderPlan?: (step: TWorkflowStep) => ReactNode
  renderDetails?: (step: TWorkflowStep) => ReactNode
}

const ReadOnly = createContext(false)
const DetailsRenderer = createContext<
  ((step: TWorkflowStep) => ReactNode) | undefined
>(undefined)

const useDetailsRenderer = () => useContext(DetailsRenderer)

const StepTiming = ({ step }: { step: TWorkflowStep }) => {
  if (step.finished)
    return (
      <Duration
        variant="subtext"
        theme="neutral"
        nanoseconds={step.execution_time}
      />
    )
  if (step.status?.status === 'in-progress')
    return <RunningClock startedAt={step.started_at} label="" />
  return null
}

const attemptsOf = (
  step: TWorkflowStep,
  prior: ILiveAttempt[],
  logs: TOTELLog[]
): ILiveAttempt[] => [
  ...prior,
  {
    number: prior.length + 1,
    status: step.status?.status ?? 'pending',
    description: step.status?.status_human_description,
    startedAt: step.started_at,
    executionNs: step.execution_time,
    logs,
  },
]

const AutoApprovedBadge = ({
  step,
  compact = false,
}: {
  step: TWorkflowStep
  compact?: boolean
}) => {
  const badge = getAutoApprovedBadge(step)
  if (!badge) return null
  return (
    <Badge {...badge} size="sm">
      {compact ? 'Auto' : badge.children}
    </Badge>
  )
}

const StepAttemptLabel = ({
  step,
  attemptCount,
}: {
  step: TWorkflowStep
  attemptCount: number
}) => {
  if (step.status?.status === 'failed-pending-retry')
    return (
      <Text variant="subtext" weight="strong" theme="warn" nowrap>
        {step.retryable ? 'Needs action' : 'Retrying'}
      </Text>
    )
  if (step.status?.status === 'user-skipped')
    return (
      <Text variant="subtext" theme="neutral" nowrap>
        Skipped
      </Text>
    )
  if (attemptCount > 1)
    return (
      <Text variant="subtext" theme="neutral" nowrap>
        {attemptCount} attempts
      </Text>
    )
  return null
}

const StepSubline = ({ step }: { step: TWorkflowStep }) => {
  const { denyViolations, warnViolations, skipFindings } =
    getPolicyViolationCounts(step)
  const segments = [
    <Status key="status" status={step.status?.status ?? 'unknown'}>
      {stepStatusLabel(step)}
    </Status>,
    step.finished || step.status?.status === 'in-progress' ? (
      <StepTiming key="timing" step={step} />
    ) : null,
    denyViolations.length > 0 ? (
      <PolicyViolationsTooltip
        key="deny"
        kind="deny"
        violations={denyViolations}
      />
    ) : null,
    warnViolations.length > 0 ? (
      <PolicyViolationsTooltip
        key="warn"
        kind="warn"
        violations={warnViolations}
      />
    ) : null,
    skipFindings.length > 0 ? (
      <Text key="skip" variant="subtext" theme="neutral" nowrap>
        {skipFindings.length} skipped
      </Text>
    ) : null,
  ].filter(Boolean)

  return (
    <span className="flex flex-wrap items-center gap-x-1.5">
      {segments.flatMap((segment, index) =>
        index === 0
          ? [segment]
          : [
              <Text key={`dot-${index}`} variant="subtext" theme="neutral">
                ·
              </Text>,
              segment,
            ]
      )}
    </span>
  )
}

const PLACEHOLDER_WIDTHS = [22, 16, 26, 18, 14]

const PlaceholderStepRows = () => (
  <>
    {PLACEHOLDER_WIDTHS.map((width, index) => (
      <div
        key={index}
        aria-hidden
        className="flex items-center gap-3 px-3 py-2"
      >
        <Status loading variant="timeline" />
        <Text loading loadingWidth={width} />
      </div>
    ))}
  </>
)

const GeneratingStepsRow = () => (
  <div role="status" className="flex items-center gap-3 px-3 py-2">
    <span className="flex size-[26px] shrink-0 items-center justify-center">
      <Loading className="size-5 text-cool-grey-500 dark:text-white/50" />
    </span>
    <Text theme="neutral">Generating more steps…</Text>
  </div>
)

const NoSteps = ({ generating }: { generating: boolean }) =>
  generating ? (
    <div role="status" className="flex flex-col gap-1">
      <span className="flex items-center gap-2">
        <Loading className="size-5 text-cool-grey-500 dark:text-white/50" />
        <Text variant="h3" weight="strong">
          Generating workflow steps
        </Text>
      </span>
      <Text variant="subtext" theme="neutral">
        Steps appear here as the workflow plans them.
      </Text>
    </div>
  ) : (
    <EmptyState
      variant="table"
      emptyTitle="Workflow steps not available"
      emptyMessage="This workflow finished without any steps to show."
    />
  )

const StepsHeader = ({
  steps,
  layout,
  onLayoutChange,
}: {
  steps: TWorkflowStep[]
  layout: TLiveLayout
  onLayoutChange: (layout: TLiveLayout) => void
}) => (
  <div className="flex shrink-0 items-center justify-between gap-3 bg-elevation-1 py-2 pr-2 pl-3">
    <span className="flex items-baseline gap-2">
      <Text weight="strong">Steps</Text>
      {steps.length ? (
        <Text variant="subtext" theme="neutral">
          {steps.filter((step) => step.finished).length} of {steps.length}
        </Text>
      ) : null}
    </span>
    <ToggleButton<TLiveLayout>
      label="Live view layout"
      size="md"
      value={layout}
      onChange={onLayoutChange}
      options={[
        {
          value: 'rail',
          label: <Icon variant="SidebarSimpleIcon" size={16} />,
          ariaLabel: 'Side rail',
        },
        {
          value: 'steps',
          label: <Icon variant="ListBulletsIcon" size={16} />,
          ariaLabel: 'Steps',
        },
      ]}
    />
  </div>
)

const StepRail = ({
  header,
  generating,
  steps,
  attemptsByStep,
  selectedId,
  onSelect,
}: {
  header: ReactNode
  generating: boolean
  steps: TWorkflowStep[]
  attemptsByStep: Record<string, ILiveAttempt[]>
  selectedId?: string
  onSelect: (id: string) => void
}) => {
  const navRef = useRef<HTMLElement>(null)

  useEffect(() => {
    const nav = navRef.current
    const current = nav?.querySelector<HTMLElement>('[aria-current="step"]')
    if (!nav || !current) return

    const offset =
      current.getBoundingClientRect().top - nav.getBoundingClientRect().top
    if (offset < 0) nav.scrollTop += offset
    else if (offset + current.offsetHeight > nav.clientHeight)
      nav.scrollTop += offset + current.offsetHeight - nav.clientHeight
  }, [selectedId])

  return (
    <div className="flex flex-col divide-y overflow-hidden rounded-md border bg-elevation-1 lg:sticky lg:top-0 lg:max-h-[calc(100vh-2rem)]">
      {header}
      <nav
        ref={navRef}
        aria-label="Workflow steps"
        className="flex min-h-0 flex-col gap-0.5 overflow-y-auto p-1.5 empty:hidden"
      >
        {steps.map((step) => (
          <Tooltip
            key={step.id}
            className="!w-full"
            position="right"
            tipContent={
              <StepTooltipContent
                step={step}
                steps={steps}
                attempts={attemptsByStep[step.id ?? '']}
              />
            }
            tipContentClassName="!whitespace-normal"
          >
            <button
              type="button"
              aria-current={step.id === selectedId ? 'step' : undefined}
              className={cn(
                'flex w-full items-center justify-between gap-3 rounded-md px-3 py-2 text-left cursor-pointer',
                'hover:bg-black/5 dark:hover:bg-white/10',
                'focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-primary-600',
                { 'bg-black/5 dark:bg-white/10': step.id === selectedId }
              )}
              onClick={() => onSelect(step.id ?? '')}
            >
              <span className="flex min-w-0 items-center gap-3">
                <Status
                  isWithoutText
                  status={step.status?.status || 'unknown'}
                  variant="timeline"
                />
                <Text nowrap className="truncate">
                  {getWorkflowStepTitle(step)}
                </Text>
              </span>
              <span className="flex shrink-0 items-center gap-2">
                <AutoApprovedBadge step={step} compact />
                <StepAttemptLabel
                  step={step}
                  attemptCount={attemptsByStep[step.id ?? '']?.length ?? 1}
                />
                <StepTiming step={step} />
              </span>
            </button>
          </Tooltip>
        ))}
        {generating ? (
          steps.length ? (
            <GeneratingStepsRow />
          ) : (
            <PlaceholderStepRows />
          )
        ) : null}
      </nav>
    </div>
  )
}

const FailedStepPrompt = ({
  step,
  isSelected,
  onRetry,
  onSkip,
  onView,
}: {
  step: TWorkflowStep
  isSelected: boolean
  onRetry?: () => void
  onSkip?: () => void
  onView: () => void
}) => {
  const banner = getStepBanner(step)

  return (
    <Banner className="@container" theme="error">
      <div className="flex flex-col gap-2">
        <div className="flex flex-col">
          <Text weight="strong">
            {isSelected
              ? banner?.title
              : `${getWorkflowStepTitle(step)} needs your attention`}
          </Text>
          {isSelected ? (
            <Text variant="subtext" theme="neutral">
              {step.status?.composite_error?.message || banner?.copy}
            </Text>
          ) : null}
        </div>

        <div className="flex self-end gap-2">
          {isSelected ? (
            <>
              {onSkip ? (
                <Button variant="danger" onClick={onSkip}>
                  Skip step
                </Button>
              ) : step.skippable ? (
                <SkipStepButton step={step} variant="danger" />
              ) : null}
              {onRetry ? (
                <Button variant="primary" onClick={onRetry}>
                  Retry step
                </Button>
              ) : (
                <RetryStepButton step={step} variant="primary" />
              )}
            </>
          ) : (
            <Button onClick={onView}>View step</Button>
          )}
        </div>
      </div>
    </Banner>
  )
}

const ApprovalPrompt = ({
  step,
  isSelected,
  onApprove,
  onDeny,
  onView,
  onViewPlan,
}: {
  step: TWorkflowStep
  isSelected: boolean
  onApprove?: () => void
  onDeny?: () => void
  onView: () => void
  onViewPlan?: () => void
}) => {
  const copy =
    APPROVAL_BANNER_COPY[
      (step.approval?.type ??
        'terraform_plan') as keyof typeof APPROVAL_BANNER_COPY
    ]

  return (
    <Banner className="@container" theme="warn">
      <div className="flex flex-col gap-2">
        <div className="flex flex-col">
          <Text weight="strong">
            {isSelected
              ? copy.title
              : `${getWorkflowStepTitle(step)} is waiting for approval`}
          </Text>
          {isSelected ? (
            <Text variant="subtext" theme="neutral">
              {copy.message}
            </Text>
          ) : null}
        </div>

        <div className="flex self-end gap-2">
          {isSelected ? (
            <>
              {onViewPlan ? (
                <Button onClick={onViewPlan}>View plan</Button>
              ) : null}
              {onDeny ? (
                <Button onClick={onDeny}>Deny plan</Button>
              ) : (
                <DenyPlanButton step={step} />
              )}
              {onApprove ? (
                <Button variant="primary" onClick={onApprove}>
                  Approve plan
                </Button>
              ) : (
                <ApprovePlanButton step={step} variant="primary" />
              )}
            </>
          ) : (
            <Button onClick={onView}>View step</Button>
          )}
        </div>
      </div>
    </Banner>
  )
}

const StepLogsView = ({
  attempt,
  bounded,
  isLatest,
  logs,
  step,
  streamed = false,
}: {
  attempt: number
  bounded?: boolean
  isLatest: boolean
  logs: TOTELLog[]
  step: TWorkflowStep
  streamed?: boolean
}) => {
  const scrollRef = useRef<HTMLElement>(null)
  const programmatic = useRef(false)
  const jumpCleanup = useRef<(() => void) | undefined>(undefined)
  const [searchParams] = useSearchParams()
  const preferences = useContext(DashboardPreferencesContext)
  const oldestFirst =
    resolveLogSortDirection(
      searchParams,
      preferences?.logSort ?? DEFAULT_LOG_SORT
    ) === 'asc'
  const status = step.status?.status ?? ''
  const deciding =
    status === 'approval-awaiting' ||
    (status === 'failed-pending-retry' && !!step.retryable)
  const stick =
    !!bounded &&
    oldestFirst &&
    isLatest &&
    LIVE_STATUSES.has(status) &&
    !deciding
  const [following, setFollowing] = useState(true)
  const followingRef = useRef(following)
  const stickRef = useRef(stick)
  followingRef.current = following
  stickRef.current = stick

  const setScrollNode = useCallback((node: HTMLElement | null) => {
    scrollRef.current = node
    if (!node || !stickRef.current || !followingRef.current) return
    programmatic.current = true
    node.scrollTop = node.scrollHeight
    requestAnimationFrame(() => {
      programmatic.current = false
    })
  }, [])

  useEffect(() => {
    setFollowing(stick)
  }, [stick])

  useEffect(() => () => jumpCleanup.current?.(), [])

  const jumpToLatest = () => {
    const el = scrollRef.current
    if (!el) return
    jumpCleanup.current?.()
    const reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    if (reduce) {
      programmatic.current = true
      el.scrollTop = el.scrollHeight
      setFollowing(true)
      return
    }
    programmatic.current = true
    let last = el.scrollTop
    let stopped = false
    const stop = (follow: boolean) => {
      if (stopped) return
      stopped = true
      el.removeEventListener('scroll', onScroll)
      el.removeEventListener('scrollend', onEnd)
      window.clearTimeout(timer)
      jumpCleanup.current = undefined
      if (follow) setFollowing(true)
      else programmatic.current = false
    }
    const onScroll = () => {
      if (el.scrollTop < last - 2) stop(false)
      else last = el.scrollTop
    }
    const onEnd = () => {
      const max = el.scrollHeight - el.clientHeight
      if (max - el.scrollTop > 2) {
        last = el.scrollTop
        el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' })
        return
      }
      stop(true)
    }
    const timer = window.setTimeout(() => stop(true), 2000)
    el.addEventListener('scroll', onScroll)
    el.addEventListener('scrollend', onEnd)
    jumpCleanup.current = () => stop(false)
    el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' })
  }

  useEffect(() => {
    if (!stick || !following) return
    const el = scrollRef.current
    if (!el) return
    programmatic.current = true
    el.scrollTop = el.scrollHeight
    requestAnimationFrame(() => {
      programmatic.current = false
    })
  }, [following, logs.length, stick])

  const onScroll = () => {
    if (programmatic.current || !stick || !following) return
    const el = scrollRef.current
    if (!el) return
    const atEnd = el.scrollHeight - el.scrollTop - el.clientHeight < 24
    if (!atEnd) setFollowing(false)
  }

  const logsView = (
    <LogViewerProvider>
      <SSELogs
        scrollBody={
          bounded
            ? {
                id: `live-step-${step.id}-log-scroll`,
                className: 'max-h-[50vh]',
                ref: setScrollNode,
                onScroll,
                overlay:
                  stick && !following ? (
                    <Button
                      variant="secondary"
                      size="sm"
                      onClick={jumpToLatest}
                      className="absolute right-6 bottom-3 z-10"
                    >
                      Jump to latest
                      <Icon variant="ArrowDownIcon" size={12} />
                    </Button>
                  ) : null,
              }
            : undefined
        }
      />
    </LogViewerProvider>
  )

  if (streamed) return logsView

  return (
    <LogStreamContext.Provider
      key={`${step.id}-${attempt}`}
      value={{
        logs,
        logStreamId: `${step.id}-${attempt}`,
        isLoading: false,
        isCatchingUp: false,
        error: null,
        connectionState:
          isLatest && LIVE_STATUSES.has(status) ? 'connected' : 'disconnected',
      }}
    >
      {logsView}
    </LogStreamContext.Provider>
  )
}

const StreamedStepLogs = (
  props: Omit<Parameters<typeof StepLogsView>[0], 'logs' | 'streamed'>
) => {
  const { logs } = useLogStreamData()
  return <StepLogsView {...props} logs={logs} streamed />
}

const StepLogs = ({
  logs,
  ...props
}: Omit<Parameters<typeof StepLogsView>[0], 'streamed'>) => {
  const streamId = useStepLogStreamId(props.step, logs.length === 0)
  if (!streamId || logs.length > 0)
    return <StepLogsView {...props} logs={logs} />
  return (
    <LogStreamProvider logStreamId={streamId} renderWhilePending>
      <StreamedStepLogs {...props} />
    </LogStreamProvider>
  )
}

const StepSummary = ({ step }: { step: TWorkflowStep }) => {
  const readOnly = useContext(ReadOnly)
  const status = step.status?.status ?? ''
  const prompted = status === 'failed-pending-retry' && !!step.retryable
  if (status === 'error' || (status === 'failed-pending-retry' && !prompted))
    return <StepBanner step={step} readOnly={readOnly} />
  if (status === 'user-skipped' || prompted) return null
  const copy =
    step.status?.status_human_description ||
    SUMMARY_COPY[status] ||
    SUMMARY_COPY.success
  return (
    <Text variant="subtext" theme="neutral">
      {copy}
    </Text>
  )
}

const AttemptDropdown = ({
  stepId,
  attempts,
  picked,
  onPickAttempt,
}: {
  stepId?: string
  attempts: ILiveAttempt[]
  picked?: ILiveAttempt
  onPickAttempt: (attempt?: number) => void
}) => {
  if (attempts.length < 2) return null
  const latest = attempts.at(-1)!
  const current = picked ?? latest
  return (
    <Dropdown
      id={`attempts-${stepId}`}
      alignment="right"
      buttonText={`Attempt ${current.number} of ${attempts.length}`}
    >
      <Menu className="max-h-80 min-w-64 overflow-y-auto">
        {attempts.toReversed().map((item) => {
          const time = item.startedAt ?? item.step?.started_at
          return (
            <Button
              key={item.number}
              isMenuButton
              aria-current={item === current ? 'true' : undefined}
              onClick={() =>
                onPickAttempt(item === latest ? undefined : item.number)
              }
            >
              <span className="flex w-full items-center gap-3 whitespace-nowrap">
                <span className="w-4">
                  {item === current && <Icon variant="CheckIcon" size={16} />}
                </span>
                Attempt {item.number}
                <Status status={item.status}>
                  {item.status === 'error' ? 'Failed' : undefined}
                </Status>
                {time && (
                  <Time
                    time={time}
                    format="time-only"
                    variant="subtext"
                    theme="neutral"
                    className="ml-auto"
                  />
                )}
              </span>
            </Button>
          )
        })}
      </Menu>
    </Dropdown>
  )
}

const StepOutput = ({
  step,
  kind,
  attempt,
  latestAttempt,
  bounded = false,
  emptyClassName = 'h-[28rem]',
}: {
  step: TWorkflowStep
  kind: TLiveStepKind
  attempt?: ILiveAttempt
  latestAttempt: boolean
  bounded?: boolean
  emptyClassName?: string
}) => {
  const renderDetails = useDetailsRenderer()
  const readOnly = useContext(ReadOnly)
  const status = attempt?.status ?? 'pending'
  const empty = emptyCopy(status, kind)

  if (!attempt || NOT_STARTED_STATUSES.has(status))
    return (
      <div
        className={cn('flex items-center rounded-md border', emptyClassName)}
      >
        <EmptyState
          variant="table"
          emptyTitle={empty.title}
          emptyMessage={empty.message}
        />
      </div>
    )

  const target = attempt.step ?? step
  const cause = target.status?.composite_error?.message
  const raw = target.status?.status_human_description
  const summary =
    cause ||
    (raw?.startsWith('job did not finish successfully')
      ? 'Job failed. See the logs for details.'
      : raw || 'Step failed')
  const failed =
    target.status?.status === 'error' ||
    ((!latestAttempt || readOnly) &&
      target.status?.status === 'failed-pending-retry')
  return (
    <div className="flex min-w-0 flex-col gap-3">
      {failed && (
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <Text weight="strong" className="break-words">
              {summary}
            </Text>
            {raw && summary !== raw && (
              <Disclosure title="Execution details">
                <Text
                  variant="subtext"
                  className="whitespace-pre-wrap break-words"
                >
                  {raw}
                </Text>
              </Disclosure>
            )}
          </div>
          {latestAttempt && !readOnly && <StepButtons step={target} />}
        </div>
      )}
      {kind === 'details' ? (
        renderDetails ? (
          renderDetails(target)
        ) : (
          <StepDetailsBody step={target} />
        )
      ) : kind === 'summary' ? (
        !failed && <StepSummary step={target} />
      ) : (
        <StepLogs
          key={target.id}
          attempt={attempt.number}
          bounded={bounded}
          isLatest={latestAttempt}
          logs={attempt.logs}
          step={target}
        />
      )}
    </div>
  )
}

const StepAccordionRow = ({
  step,
  steps,
  kind,
  attempts,
  open,
  onToggle,
  pickedAttempt,
  onPickAttempt,
  autoApprove,
  onApprove,
  onDeny,
  onRetry,
  onSkip,
  onViewPlan,
}: {
  step: TWorkflowStep
  steps: TWorkflowStep[]
  kind: TLiveStepKind
  attempts: ILiveAttempt[]
  open: boolean
  onToggle: () => void
  pickedAttempt?: number
  onPickAttempt: (attempt?: number) => void
  autoApprove: boolean
  onApprove?: () => void
  onDeny?: () => void
  onRetry?: () => void
  onSkip?: () => void
  onViewPlan?: (step: TWorkflowStep) => void
}) => {
  const [shown, setShown] = useState(open)
  const bodyRef = useRef<HTMLDivElement>(null)
  const id = step.id ?? ''
  const prior = attempts.find((item) => item.number === pickedAttempt)
  const plan = prior ? undefined : planStepFor(step, steps)
  const readOnly = useContext(ReadOnly)
  const awaiting =
    !prior &&
    !readOnly &&
    step.status?.status === 'approval-awaiting' &&
    !autoApprove
  const failed =
    !prior &&
    !readOnly &&
    step.status?.status === 'failed-pending-retry' &&
    !!step.retryable
  const skipped =
    !prior && step.status?.status === 'user-skipped'
      ? getStepBanner(step)
      : undefined

  if (open && !shown) setShown(true)

  useEffect(() => {
    if (bodyRef.current) bodyRef.current.inert = !open
  }, [open, shown])

  useEffect(() => {
    if (open) return
    const timeout = setTimeout(() => setShown(false), HEIGHT_MS)
    return () => clearTimeout(timeout)
  }, [open])

  const headerContent = (caret: boolean) => (
    <>
      <span className="flex min-w-0 items-center gap-3">
        <Status
          isWithoutText
          status={step.status?.status || 'unknown'}
          variant="timeline"
        />
        <Text nowrap className="truncate">
          {getWorkflowStepTitle(step)}
        </Text>
      </span>
      <span className="flex shrink-0 items-center gap-2">
        <AutoApprovedBadge step={step} />
        <StepAttemptLabel step={step} attemptCount={attempts.length || 1} />
        <StepTiming step={step} />
        {caret ? (
          <Icon variant={open ? 'CaretUpIcon' : 'CaretDownIcon'} size={16} />
        ) : (
          <span aria-hidden className="size-4" />
        )}
      </span>
    </>
  )

  if (!isExpandable(kind, step))
    return (
      <div
        id={`live-step-${id}`}
        className="flex w-full scroll-mt-4 items-center justify-between gap-3 px-3 py-2"
      >
        {headerContent(false)}
      </div>
    )

  return (
    <div className="flex flex-col">
      <button
        type="button"
        id={`live-step-${id}`}
        aria-expanded={open}
        aria-controls={`live-step-${id}-logs`}
        className={cn(
          'flex w-full scroll-mt-4 items-center justify-between gap-3 px-3 py-2 text-left cursor-pointer',
          'hover:bg-black/5 dark:hover:bg-white/10',
          'focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-primary-600',
          { 'bg-black/5 dark:bg-white/10': open }
        )}
        onClick={onToggle}
      >
        {headerContent(true)}
      </button>
      <div
        className={cn(
          'grid grid-cols-1 transition-[grid-template-rows] duration-(--duration-fast) ease-cubic motion-reduce:transition-none',
          open ? 'grid-rows-[1fr]' : 'grid-rows-[0fr]'
        )}
      >
        <div
          ref={bodyRef}
          id={`live-step-${id}-logs`}
          aria-hidden={!open}
          className={cn(
            'min-h-0',
            open ? 'overflow-visible' : 'overflow-hidden'
          )}
        >
          {shown ? (
            <div className="flex flex-col gap-4 border-t px-3 py-4">
              {awaiting ? (
                <ApprovalPrompt
                  step={step}
                  isSelected
                  onApprove={onApprove}
                  onDeny={onDeny}
                  onView={() => onToggle()}
                  onViewPlan={
                    plan && onViewPlan ? () => onViewPlan(plan) : undefined
                  }
                />
              ) : null}
              <div className="flex flex-wrap items-center gap-3">
                <div className="mr-auto">
                  <StepSubline step={prior?.step ?? step} />
                </div>
                <AttemptDropdown
                  stepId={id}
                  attempts={attempts}
                  picked={prior}
                  onPickAttempt={onPickAttempt}
                />
                {plan && onViewPlan ? (
                  <Button onClick={() => onViewPlan(plan)}>View plan</Button>
                ) : null}
              </div>
              {failed ? (
                <FailedStepPrompt
                  step={step}
                  isSelected
                  onRetry={onRetry}
                  onSkip={onSkip}
                  onView={() => onToggle()}
                />
              ) : null}
              {skipped ? (
                <Banner theme={skipped.theme}>
                  <div className="flex flex-col">
                    <Text weight="strong">{skipped.title}</Text>
                    <Text variant="subtext" theme="neutral">
                      {skipped.copy}
                    </Text>
                  </div>
                </Banner>
              ) : null}
              <StepOutput
                step={step}
                kind={kind}
                attempt={prior ?? attempts.at(-1)}
                latestAttempt={!prior}
                bounded
                emptyClassName="min-h-40"
              />
            </div>
          ) : null}
        </div>
      </div>
    </div>
  )
}

const StepAccordion = ({
  header,
  generating,
  steps,
  kinds,
  attemptsByStep,
  pickedAttempts,
  onPickAttempt,
  autoApprove,
  onApprove,
  onDeny,
  onRetry,
  onSkip,
  onViewPlan,
}: {
  header: ReactNode
  generating: boolean
  steps: TWorkflowStep[]
  kinds: Record<string, TLiveStepKind>
  attemptsByStep: Record<string, ILiveAttempt[]>
  pickedAttempts: Record<string, number | undefined>
  onPickAttempt: (id: string, attempt?: number) => void
  autoApprove: boolean
  onApprove?: () => void
  onDeny?: () => void
  onRetry?: () => void
  onSkip?: () => void
  onViewPlan?: (step: TWorkflowStep) => void
}) => {
  const active = steps.find((step) =>
    CURRENT_STATUSES.has(step.status?.status ?? '')
  )
  const activeId = active?.id
  const attentionKey = activeId ? `${activeId}:${active.status?.status}` : ''
  const runKey = steps[0]?.started_at ?? ''
  const progressKey = steps
    .map((step) => `${step.id ?? ''}:${step.status?.status ?? ''}`)
    .join('|')
  const [open, setOpen] = useState<Record<string, boolean>>(() =>
    activeId ? { [activeId]: true } : {}
  )
  const seen = useRef(new Set(attentionKey ? [attentionKey] : []))
  const held = useRef(new Set<string>())
  const run = useRef(runKey)
  const followed = useRef(activeId)
  const scrollTimer = useRef<number | undefined>(undefined)
  const deciding =
    active?.status?.status === 'approval-awaiting' ||
    (active?.status?.status === 'failed-pending-retry' && !!active.retryable)

  useEffect(() => () => window.clearTimeout(scrollTimer.current), [])

  useEffect(() => {
    const restarted = run.current !== runKey
    if (restarted) {
      run.current = runKey
      seen.current = new Set()
      held.current = new Set()
      followed.current = undefined
    }

    const closeFinished = (current: Record<string, boolean>) => {
      const next = restarted ? {} : { ...current }
      for (const step of steps) {
        const id = step.id ?? ''
        if (!id || id === activeId || held.current.has(id)) continue
        if (!CURRENT_STATUSES.has(step.status?.status ?? '')) next[id] = false
      }
      return next
    }

    if (!activeId || !attentionKey) {
      setOpen((current) => (restarted ? {} : closeFinished(current)))
      followed.current = undefined
      return
    }

    const shouldFollow = restarted || !seen.current.has(attentionKey)
    if (!shouldFollow) return
    seen.current.add(attentionKey)
    setOpen((current) => {
      const next = closeFinished(current)
      next[activeId] = true
      return next
    })

    const stepChanged = activeId !== followed.current
    followed.current = activeId
    if (!stepChanged && !deciding) return
    if (!isExpandable(kinds[activeId] ?? 'logs', active)) return
    window.clearTimeout(scrollTimer.current)
    scrollTimer.current = window.setTimeout(() => {
      const el = document.getElementById(`live-step-${activeId}`)
      if (!el) return
      let last = el.getBoundingClientRect().top
      let frames = 0
      const settle = () => {
        const top = el.getBoundingClientRect().top
        frames += 1
        if (frames < 30 && Math.abs(top - last) > 1) {
          last = top
          requestAnimationFrame(settle)
          return
        }
        el.scrollIntoView({ behavior: 'smooth', block: 'start' })
      }
      requestAnimationFrame(settle)
    }, HEIGHT_MS)
  }, [activeId, attentionKey, progressKey, runKey])

  return (
    <div className="flex flex-col divide-y overflow-hidden rounded-md border">
      {header}
      {steps.map((step) => {
        const id = step.id ?? ''
        return (
          <StepAccordionRow
            key={id}
            step={step}
            steps={steps}
            kind={kinds[id] ?? 'logs'}
            attempts={attemptsByStep[id] ?? []}
            open={!!open[id] && isExpandable(kinds[id] ?? 'logs', step)}
            onToggle={() =>
              setOpen((current) => {
                const next = !current[id]
                if (next) held.current.add(id)
                else held.current.delete(id)
                return { ...current, [id]: next }
              })
            }
            pickedAttempt={pickedAttempts[id]}
            onPickAttempt={(attempt) => onPickAttempt(id, attempt)}
            autoApprove={autoApprove}
            onApprove={onApprove}
            onDeny={onDeny}
            onRetry={onRetry}
            onSkip={onSkip}
            onViewPlan={onViewPlan}
          />
        )
      })}
      {generating ? (
        steps.length ? (
          <GeneratingStepsRow />
        ) : (
          <PlaceholderStepRows />
        )
      ) : steps.length ? null : (
        <NoSteps generating={false} />
      )}
    </div>
  )
}

export const DeploymentLiveView = ({
  readOnly = false,
  steps,
  generating = false,
  logs = {},
  attempts = {},
  autoApprove = false,
  onApprove,
  onDeny,
  onRetry,
  onSkip,
  onViewPlan,
  renderPlan,
  renderDetails,
}: ILiveView) => {
  const { addPanel, removePanel } = useSurfaces()
  const [layout, setLayout] = useState<TLiveLayout>('rail')
  const [picked, setPicked] = useState<string>()
  const [pickedAttempts, setPickedAttempts] = useState<
    Record<string, number | undefined>
  >({})

  const current =
    steps.find((step) => CURRENT_STATUSES.has(step.status?.status ?? '')) ??
    steps[steps.length - 1]
  const selected = steps.find((step) => step.id === picked) ?? current
  const awaiting = steps.find(
    (step) => step.status?.status === 'approval-awaiting'
  )
  const openPlan = (planStep: TWorkflowStep) => {
    const canRespond =
      !readOnly &&
      planStep.status?.status === 'approval-awaiting' &&
      !autoApprove

    addPanel(
      <Panel
        size="3/4"
        heading={`Plan for ${getWorkflowStepTitle(planStep)}`}
        footer={
          canRespond ? (
            <>
              <Button
                onClick={() => {
                  removePanel(PLAN_PANEL_ID)
                  onDeny?.()
                }}
              >
                Deny plan
              </Button>
              <Button
                variant="primary"
                onClick={() => {
                  removePanel(PLAN_PANEL_ID)
                  onApprove?.()
                }}
              >
                Approve plan
              </Button>
            </>
          ) : undefined
        }
      >
        {renderPlan?.(planStep)}
      </Panel>,
      undefined,
      PLAN_PANEL_ID
    )
  }
  const viewPlan = (planStep: TWorkflowStep) => {
    if (onViewPlan) onViewPlan(planStep)
    else if (renderPlan) openPlan(planStep)
  }
  const canViewPlan = !!(onViewPlan || renderPlan)
  const selectedPlan = selected ? planStepFor(selected, steps) : undefined
  const failed = steps.find(
    (step) => step.status?.status === 'failed-pending-retry' && step.retryable
  )
  const skippedBanner =
    selected?.status?.status === 'user-skipped'
      ? getStepBanner(selected)
      : undefined
  const attemptsByStep = Object.fromEntries(
    steps.map((step) => [
      step.id ?? '',
      attemptsOf(
        step,
        attempts[step.id ?? ''] ?? [],
        logs[step.id ?? ''] ?? []
      ),
    ])
  )
  const selectedAttempts = attemptsByStep[selected?.id ?? ''] ?? []
  const prior = selectedAttempts.find(
    (item) => item.number === pickedAttempts[selected?.id ?? '']
  )
  const kinds = Object.fromEntries(
    steps.map((step) => [
      step.id ?? '',
      liveStepKind(step, Object.hasOwn(logs, step.id ?? '')),
    ])
  )

  const header = (
    <StepsHeader steps={steps} layout={layout} onLayoutChange={setLayout} />
  )

  return (
    <ReadOnly.Provider value={readOnly}>
      <DetailsRenderer.Provider value={renderDetails}>
        <div className="flex flex-col gap-4">
          {layout === 'rail' ? (
            <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-[18rem_minmax(0,1fr)]">
              <StepRail
                header={header}
                generating={generating}
                steps={steps}
                attemptsByStep={attemptsByStep}
                selectedId={selected?.id}
                onSelect={(id) =>
                  setPicked(id === current?.id ? undefined : id)
                }
              />

              <div className="flex min-w-0 flex-col gap-4">
                {steps.length ? null : <NoSteps generating={generating} />}

                {!readOnly &&
                awaiting &&
                !autoApprove &&
                !(prior && awaiting.id === selected?.id) ? (
                  <ApprovalPrompt
                    step={awaiting}
                    isSelected={awaiting.id === selected?.id}
                    onApprove={onApprove}
                    onDeny={onDeny}
                    onView={() => setPicked(awaiting.id)}
                    onViewPlan={
                      canViewPlan ? () => viewPlan(awaiting) : undefined
                    }
                  />
                ) : null}

                {selected ? (
                  <div className="flex flex-wrap items-center gap-3">
                    <div className="mr-auto flex min-w-0 flex-col gap-1">
                      <Text variant="h3" weight="strong">
                        {getWorkflowStepTitle(selected)}
                      </Text>
                      <StepSubline step={prior?.step ?? selected} />
                    </div>
                    <AttemptDropdown
                      stepId={selected.id}
                      attempts={selectedAttempts}
                      picked={prior}
                      onPickAttempt={(attempt) =>
                        setPickedAttempts((current) => ({
                          ...current,
                          [selected.id ?? '']: attempt,
                        }))
                      }
                    />
                    {!prior && selectedPlan && canViewPlan ? (
                      <Button onClick={() => viewPlan(selectedPlan)}>
                        View plan
                      </Button>
                    ) : null}
                  </div>
                ) : null}

                {!readOnly &&
                failed &&
                !(prior && failed.id === selected?.id) ? (
                  <FailedStepPrompt
                    step={failed}
                    isSelected={failed.id === selected?.id}
                    onRetry={onRetry}
                    onSkip={onSkip}
                    onView={() => setPicked(failed.id)}
                  />
                ) : null}

                {!prior && skippedBanner ? (
                  <Banner theme={skippedBanner.theme}>
                    <div className="flex flex-col">
                      <Text weight="strong">{skippedBanner.title}</Text>
                      <Text variant="subtext" theme="neutral">
                        {skippedBanner.copy}
                      </Text>
                    </div>
                  </Banner>
                ) : null}

                {selected ? (
                  <StepOutput
                    step={selected}
                    kind={kinds[selected.id ?? ''] ?? 'logs'}
                    attempt={prior ?? selectedAttempts.at(-1)}
                    latestAttempt={!prior}
                  />
                ) : null}
              </div>
            </div>
          ) : (
            <StepAccordion
              header={header}
              generating={generating}
              steps={steps}
              kinds={kinds}
              attemptsByStep={attemptsByStep}
              pickedAttempts={pickedAttempts}
              onPickAttempt={(id, attempt) =>
                setPickedAttempts((current) => ({ ...current, [id]: attempt }))
              }
              autoApprove={autoApprove}
              onApprove={onApprove}
              onDeny={onDeny}
              onRetry={onRetry}
              onSkip={onSkip}
              onViewPlan={canViewPlan ? viewPlan : undefined}
            />
          )}
        </div>
      </DetailsRenderer.Provider>
    </ReadOnly.Provider>
  )
}
