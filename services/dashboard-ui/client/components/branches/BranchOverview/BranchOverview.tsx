import {
  useEffect,
  useState,
  type ComponentProps,
  type ReactNode,
} from 'react'
import { useSearchParams } from 'react-router'
import type { ColumnDef } from '@tanstack/react-table'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Card } from '@/components/common/Card'
import { CompositeError } from '@/components/common/CompositeError'
import { DebouncedSearchInput } from '@/components/common/DeboundedSearch'
import { Duration } from '@/components/common/Duration'
import { Icon } from '@/components/common/Icon'
import { Link } from '@/components/common/Link'
import { Loading } from '@/components/common/Loading'
import { Pagination } from '@/components/common/Pagination'
import { Status } from '@/components/common/Status'
import { Table } from '@/components/common/Table'
import { Tabs } from '@/components/common/Tabs'
import { Text } from '@/components/common/Text'
import { DeploymentStageRail } from '@/components/branches/DeploymentStageRail'
import {
  GroupApproveAllButton,
  InstallApprovalButton,
} from '@/components/branches/InstallGroupCards/InstallApprovalActions'
import { InstallStatusCounts } from '@/components/branches/InstallGroupCards/InstallStatusCounts'
import { InstallStatusTiles } from '@/components/branches/InstallGroupCards/InstallStatusTiles'
import {
  installStatusBucket,
  statusSlices,
  withQueuedInstalls,
} from '@/components/branches/InstallGroupCards/install-status'
import { stepStatusCategory } from '@/components/branches/shared/step-status'
import { Panel } from '@/components/surfaces/Panel'
import { useClearSearchParamsOnUnmount } from '@/hooks/use-clear-search-params-on-unmount'
import { usePagination } from '@/hooks/use-pagination'
import { useSurfaces } from '@/hooks/use-surfaces'
import { PaginationProvider } from '@/providers/pagination-provider'
import { cn } from '@/utils/classnames'
import type { IBranchOverview } from './overview-shared'
import type { TChangedBuildRow } from './changed-builds'
import { GroupApprovedVersion } from './GroupApprovedVersion'
import { OverviewLoadingTrack } from './OverviewLoadingTrack'
import type { TGroupApprovedVersion } from './group-approved-version'
import { isRolloutGroupComplete } from './rollout-stages'
import type { IGroupPlanApproval } from './RolloutGroupsCard'
import type { TTrackGroup, TTrackInstall, TTrackRunbook } from './RolloutTrack'
import { RunCommitSummary, RunSourceMark } from './RunSourceCard'
import type { TRunSource } from './run-source'

const groupAnchorId = (groupId: string) => `deployment-group-${groupId}`

const waitingOnSource = (kind: TRunSource['kind']) => {
  if (kind === 'pull-request') return 'Waiting on pull request'
  if (kind === 'tag') return 'Waiting on tag'
  return 'Waiting on latest commit'
}

const installCountLabel: Record<string, string> = {
  success: 'completed',
  error: 'errored',
  'in-progress': 'in progress',
  cancelled: 'cancelled',
  'pending-customer': 'pending customer',
  pending: 'pending',
  'approval-awaiting': 'awaiting approval',
}

const groupColumns =
  'items-center gap-3 px-4 md:grid-cols-[minmax(8rem,1.1fr)_minmax(8rem,0.9fr)_minmax(6rem,0.7fr)_minmax(12rem,1.6fr)_7rem]'

const approvalFor = (
  approvals: IGroupPlanApproval[] | undefined,
  name: string
) =>
  approvals?.find((item) => item.groupName.toLowerCase() === name.toLowerCase())

const completedInstalls = (group: TTrackGroup) =>
  group.installs.filter(
    (install) => installStatusBucket(install.status) === 'success'
  ).length

const installTotal = (group: TTrackGroup) =>
  Math.max(group.plannedCount ?? 0, group.installs.length)

const openGroup = (groupId: string) => {
  const reduceMotion = window.matchMedia(
    '(prefers-reduced-motion: reduce)'
  ).matches
  document.getElementById(groupAnchorId(groupId))?.scrollIntoView({
    behavior: reduceMotion ? 'auto' : 'smooth',
    block: 'center',
  })
  document.getElementById(`group-details-${groupId}`)?.click()
}

const groupMatchLabel = (group: TTrackGroup) => {
  if (group.match?.kind === 'default') return 'Default group'
  const labels = Object.entries(group.match?.labels ?? {})
  return labels.length
    ? labels.map(([key, value]) => `${key}=${value}`).join(', ')
    : undefined
}

const GroupDrawerHeading = ({ group }: { group: TTrackGroup }) => {
  const label = groupMatchLabel(group)
  return (
    <div className="flex flex-col gap-0.5">
      <Text variant="subtext" theme="neutral">
        Group information
      </Text>
      <span className="flex items-baseline gap-2">
        <Text variant="base" weight="strong" family="mono">
          {group.name}
        </Text>
        {label ? (
          <Text variant="subtext" theme="neutral" family="mono">
            {label}
          </Text>
        ) : null}
      </span>
    </div>
  )
}

const EXPAND_RUNBOOKS_THRESHOLD = 3
const INSTALLS_PAGE_SIZE = 10

const summarizeRunbooks = (
  runbooks: TTrackRunbook[]
): { status: string; label: string } => {
  const total = runbooks.length
  let errored = 0
  let running = 0
  let cancelled = 0
  let succeeded = 0
  for (const runbook of runbooks) {
    const bucket = installStatusBucket(runbook.status)
    if (bucket === 'error') errored++
    else if (bucket === 'in-progress') running++
    else if (bucket === 'cancelled') cancelled++
    else if (bucket === 'success') succeeded++
  }

  if (errored > 0) {
    return {
      status: 'error',
      label:
        total === 1
          ? '1 runbook failed'
          : `${errored}/${total} runbooks failed`,
    }
  }
  if (running > 0) {
    return {
      status: 'in-progress',
      label:
        total === 1
          ? '1 runbook running'
          : `${running}/${total} runbooks running`,
    }
  }
  if (cancelled > 0) {
    return {
      status: 'cancelled',
      label:
        total === 1
          ? '1 runbook cancelled'
          : `${cancelled}/${total} runbooks cancelled`,
    }
  }
  if (succeeded === total) {
    return {
      status: 'success',
      label: total === 1 ? '1 runbook' : `${total} runbooks`,
    }
  }
  return {
    status: 'pending',
    label:
      succeeded > 0
        ? `${succeeded}/${total} runbooks`
        : total === 1
          ? '1 runbook'
          : `${total} runbooks`,
  }
}

const InstallRunbookRuns = ({
  install,
  onSelectRunbook,
}: {
  install: TTrackInstall
  onSelectRunbook?: (install: TTrackInstall, runbook: TTrackRunbook) => void
}) => (
  <div className="border-t bg-elevation-1 py-3 pr-4 pl-10">
    <ul className="flex flex-col gap-2">
      {install.runbooks?.map((runbook) => (
        <li
          key={runbook.id}
          className="flex flex-wrap items-center justify-between gap-3"
        >
          <span className="flex min-w-0 items-baseline gap-2">
            <Text variant="subtext" family="mono" className="min-w-0 truncate">
              {runbook.name}
            </Text>
            {runbook.attempt ? (
              <Text variant="label" theme="neutral" className="shrink-0">
                Attempt {runbook.attempt + 1}
              </Text>
            ) : null}
          </span>
          <span className="flex items-center gap-3">
            <Status status={runbook.status} />
            {onSelectRunbook ? (
              <span className="flex w-24 justify-end">
                {runbook.workflowId ? (
                  <Button
                    size="sm"
                    variant="secondary"
                    onClick={() => onSelectRunbook(install, runbook)}
                  >
                    View run
                  </Button>
                ) : null}
              </span>
            ) : null}
          </span>
        </li>
      ))}
    </ul>
  </div>
)

const INSTALLS_SEARCH_PARAM = 'installs_q'
const INSTALLS_OFFSET_PARAM = 'installs_offset'

const GroupInstallListBase = ({
  group,
  onSelectInstall,
  onSelectRunbook,
}: {
  group: TTrackGroup
  onSelectInstall?: (install: TTrackInstall) => void
  onSelectRunbook?: (install: TTrackInstall, runbook: TTrackRunbook) => void
}) => {
  const defaultExpanded = group.installs.length <= EXPAND_RUNBOOKS_THRESHOLD
  const [expandedOverrides, setExpandedOverrides] = useState<
    Record<string, boolean>
  >({})
  const [searchParams] = useSearchParams()
  const { setIsPaginating } = usePagination()
  const query = searchParams.get(INSTALLS_SEARCH_PARAM) ?? ''
  const offset = Number(searchParams.get(INSTALLS_OFFSET_PARAM) ?? 0) || 0
  useClearSearchParamsOnUnmount([INSTALLS_SEARCH_PARAM, INSTALLS_OFFSET_PARAM])

  useEffect(() => {
    setIsPaginating(false)
  }, [offset, query, setIsPaginating])

  const failedInstallId = (
    group.error?.data as unknown as { install_id?: string } | undefined
  )?.install_id
  const failedInList = group.installs.some(
    (install) => install.id === failedInstallId
  )

  if (!group.installs.length) {
    return (
      <Text variant="subtext" theme="neutral">
        This group has not started deploying.
      </Text>
    )
  }

  const normalizedQuery = query.trim().toLowerCase()
  const visibleInstalls = normalizedQuery
    ? group.installs.filter(
        (install) =>
          install.name.toLowerCase().includes(normalizedQuery) ||
          install.runbooks?.some((runbook) =>
            runbook.name.toLowerCase().includes(normalizedQuery)
          )
      )
    : group.installs

  const lastPageStart =
    Math.floor(Math.max(visibleInstalls.length - 1, 0) / INSTALLS_PAGE_SIZE) *
    INSTALLS_PAGE_SIZE
  const pageStart = Math.min(offset, lastPageStart)
  const pagedInstalls = visibleInstalls.slice(
    pageStart,
    pageStart + INSTALLS_PAGE_SIZE
  )

  const anyHasRunbooks = pagedInstalls.some(
    (install) => !!install.runbooks?.length
  )
  const expandableIds = visibleInstalls
    .filter((install) => !!install.runbooks?.length)
    .map((install) => install.id)

  const isExpanded = (installId: string) =>
    expandedOverrides[installId] ?? defaultExpanded

  const toggleInstall = (installId: string) =>
    setExpandedOverrides((prev) => ({
      ...prev,
      [installId]: !(prev[installId] ?? defaultExpanded),
    }))

  const allExpanded =
    expandableIds.length > 0 && expandableIds.every((id) => isExpanded(id))

  const toggleAll = () => {
    const next = !allExpanded
    setExpandedOverrides((prev) => {
      const updated = { ...prev }
      for (const id of expandableIds) updated[id] = next
      return updated
    })
  }

  return (
    <div className="flex flex-col gap-3">
      {group.error && !failedInList && group.error.message ? (
        <Text variant="subtext" theme="error">
          {group.error.message}
        </Text>
      ) : null}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <DebouncedSearchInput
          searchParamKey={INSTALLS_SEARCH_PARAM}
          offsetParamKey={INSTALLS_OFFSET_PARAM}
          placeholder="Search installs in this group"
          labelClassName="flex-1 min-w-48 max-w-xs"
          className="w-full md:min-w-0"
        />
        {expandableIds.length > 0 ? (
          <Button size="sm" variant="ghost" onClick={toggleAll}>
            {allExpanded ? 'Collapse all' : 'Expand all'}
          </Button>
        ) : null}
      </div>
      {visibleInstalls.length === 0 ? (
        <Text variant="subtext" theme="neutral">
          No installs match &ldquo;{query.trim()}&rdquo;.
        </Text>
      ) : (
        <ul className="flex flex-col divide-y overflow-hidden rounded-md border">
          {pagedInstalls.map((install) => {
            const error =
              install.id === failedInstallId ? group.error?.message : undefined
            const hasRunbooks = !!install.runbooks?.length
            const expanded = hasRunbooks && isExpanded(install.id)
            const runbookSummary = hasRunbooks
              ? summarizeRunbooks(install.runbooks!)
              : null

            const headerContent = (
              <>
                <span className="flex min-w-0 items-center gap-2">
                  {hasRunbooks ? (
                    <Icon
                      variant={expanded ? 'CaretDownIcon' : 'CaretRightIcon'}
                      size={16}
                      className="shrink-0 text-cool-grey-500 dark:text-dark-grey-300"
                    />
                  ) : anyHasRunbooks ? (
                    <span className="w-4 shrink-0" aria-hidden />
                  ) : null}
                  {install.overviewHref ? (
                    <Link
                      href={install.overviewHref}
                      className="min-w-0 truncate font-mono"
                      onClick={(event) => event.stopPropagation()}
                    >
                      {install.name}
                    </Link>
                  ) : (
                    <Text family="mono" className="min-w-0 truncate">
                      {install.name}
                    </Text>
                  )}
                </span>
                <span className="flex flex-wrap items-center gap-3">
                  {hasRunbooks ? (
                    <>
                      <span className="flex items-center gap-1.5">
                        <Text variant="label" theme="neutral">
                          Deploy
                        </Text>
                        <Status status={install.status} />
                      </span>
                      {runbookSummary ? (
                        <span className="flex min-w-36 items-center">
                          <Status status={runbookSummary.status}>
                            {runbookSummary.label}
                          </Status>
                        </span>
                      ) : null}
                    </>
                  ) : (
                    <Status status={install.status} />
                  )}
                  {installStatusBucket(install.status) ===
                  'approval-awaiting' ? (
                    <span onClick={(event) => event.stopPropagation()}>
                      <InstallApprovalButton
                        install={install}
                        label="Approve"
                      />
                    </span>
                  ) : null}
                  {onSelectInstall ? (
                    <span
                      className="flex w-24 justify-end"
                      onClick={(event) => event.stopPropagation()}
                    >
                      {install.workflowId ? (
                        <Button
                          size="sm"
                          variant="secondary"
                          onClick={() => onSelectInstall(install)}
                        >
                          View details
                        </Button>
                      ) : null}
                    </span>
                  ) : null}
                </span>
              </>
            )

            return (
              <li key={install.id} className="flex flex-col">
                {hasRunbooks ? (
                  <div
                    role="button"
                    tabIndex={0}
                    aria-expanded={expanded}
                    onClick={() => toggleInstall(install.id)}
                    onKeyDown={(event) => {
                      if (event.key === 'Enter' || event.key === ' ') {
                        event.preventDefault()
                        toggleInstall(install.id)
                      }
                    }}
                    className="flex cursor-pointer flex-wrap items-center justify-between gap-3 px-4 py-3 select-none transition-colors hover:bg-black/5 focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary-400/80 dark:hover:bg-white/5"
                  >
                    {headerContent}
                  </div>
                ) : (
                  <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                    {headerContent}
                  </div>
                )}
                {error ? (
                  <div
                    className={cn(
                      'pr-4 pb-3',
                      anyHasRunbooks ? 'pl-10' : 'pl-4'
                    )}
                  >
                    <Text variant="subtext" theme="error">
                      {error}
                    </Text>
                  </div>
                ) : install.detail && !hasRunbooks ? (
                  <div
                    className={cn(
                      'pr-4 pb-3',
                      anyHasRunbooks ? 'pl-10' : 'pl-4'
                    )}
                  >
                    <Text variant="subtext" theme="neutral">
                      {install.detail}
                    </Text>
                  </div>
                ) : null}
                {expanded ? (
                  <InstallRunbookRuns
                    install={install}
                    onSelectRunbook={onSelectRunbook}
                  />
                ) : null}
              </li>
            )
          })}
        </ul>
      )}
      {visibleInstalls.length > INSTALLS_PAGE_SIZE ? (
        <Pagination
          hasNext={pageStart + INSTALLS_PAGE_SIZE < visibleInstalls.length}
          offset={pageStart}
          limit={INSTALLS_PAGE_SIZE}
          param={INSTALLS_OFFSET_PARAM}
        />
      ) : null}
    </div>
  )
}

const GroupInstallList = (
  props: ComponentProps<typeof GroupInstallListBase>
) => (
  <PaginationProvider>
    <GroupInstallListBase {...props} />
  </PaginationProvider>
)

const GroupDrawerBody = ({
  group,
  configChanges,
  onSelectInstall,
  onSelectRunbook,
  onApproveAll,
  cancelRollout,
}: {
  group: TTrackGroup
  configChanges?: ReactNode
  onSelectInstall?: (install: TTrackInstall) => void
  onSelectRunbook?: (install: TTrackInstall, runbook: TTrackRunbook) => void
  onApproveAll?: (groupId: string) => void
  cancelRollout?: ReactNode
}) => (
  <Tabs
    className="gap-4"
    naturalHeight
    initActiveTab="installs"
    actions={
      <span className="flex items-center gap-2">
        <GroupApproveAllButton
          groupName={group.name}
          installs={group.installs}
          onApproved={() => onApproveAll?.(group.id)}
        />
        {cancelRollout}
      </span>
    }
    tabs={{
      changes: configChanges ?? (
        <Text variant="subtext" theme="neutral">
          No config changes for this run.
        </Text>
      ),
      installs: (
        <GroupInstallList
          group={group}
          onSelectInstall={onSelectInstall}
          onSelectRunbook={onSelectRunbook}
        />
      ),
    }}
  />
)

const GroupDetails = ({
  group,
  configChanges,
  configChangesKey,
  onSelectInstall,
  onSelectRunbook,
  onApproveAll,
  cancelRollout,
}: {
  group: TTrackGroup
  configChanges?: ReactNode
  configChangesKey?: string
  onSelectInstall?: (install: TTrackInstall) => void
  onSelectRunbook?: (install: TTrackInstall, runbook: TTrackRunbook) => void
  onApproveAll?: (groupId: string) => void
  cancelRollout?: ReactNode
}) => {
  const { panels, updatePanel } = useSurfaces()
  const panelKey = `install-group-${group.id}`
  const openPanelId =
    panels.find((panel) => panel.key === panelKey && panel.isVisible)?.id ??
    null
  const errorMessage = group.error?.message
  const installSignature = group.installs
    .map(
      (install) =>
        `${install.id}:${install.status}:${install.detail ?? ''}:${(
          install.runbooks ?? []
        )
          .map(
            (runbook) =>
              `${runbook.id}:${runbook.status}:${runbook.workflowId ?? ''}`
          )
          .join('|')}`
    )
    .join(',')
  const heading = <GroupDrawerHeading group={group} />
  const body = (
    <GroupDrawerBody
      group={group}
      configChanges={configChanges}
      onSelectInstall={onSelectInstall}
      onSelectRunbook={onSelectRunbook}
      onApproveAll={onApproveAll}
      cancelRollout={cancelRollout}
    />
  )

  useEffect(() => {
    if (!openPanelId) return
    updatePanel(
      openPanelId,
      <Panel panelKey={panelKey} size="half" heading={heading}>
        {body}
      </Panel>
    )
  }, [
    openPanelId,
    errorMessage,
    installSignature,
    configChangesKey,
    cancelRollout != null,
    updatePanel,
  ])

  return (
    <Panel
      panelKey={panelKey}
      size="half"
      heading={heading}
      triggerButton={{
        children: 'View details',
        size: 'sm',
        variant: 'secondary',
        id: `group-details-${group.id}`,
      }}
    >
      {body}
    </Panel>
  )
}

const ActiveGroup = ({
  group,
  index,
  total,
  approval,
  onSelectInstall,
  onApproveAll,
  cancelRollout,
}: {
  group: TTrackGroup
  index: number
  total: number
  approval?: ReactNode
  onSelectInstall?: (install: TTrackInstall) => void
  onApproveAll?: (groupId: string) => void
  cancelRollout?: ReactNode
}) => {
  const installs = withQueuedInstalls(group.installs, group.plannedCount)
  const completed = completedInstalls(group)
  const planned = installTotal(group)
  const category = stepStatusCategory(group.status)
  const deploying = group.installs.find(
    (install) => installStatusBucket(install.status) === 'in-progress'
  )

  return (
    <Card elevation="1" className="!gap-4 !p-4" aria-current="step">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex min-w-0 flex-col gap-1">
          <Text
            variant="subtext"
            weight="strong"
            theme="info"
            aria-live="polite"
          >
            {group.status === 'cancelled'
              ? 'Rollout cancelled'
              : isRolloutGroupComplete(group.status)
                ? 'Group complete'
                : category === 'awaiting'
                  ? 'Waiting for approval'
                  : category === 'error'
                    ? 'Rollout failed'
                    : category === 'pending'
                      ? 'Not started'
                      : 'Deploying'}
            <Text as="span" variant="subtext" theme="neutral">
              {' '}
              · Group {index + 1} of {total}
            </Text>
          </Text>
          <Text variant="body" weight="strong">
            {group.name}
          </Text>
        </div>
        <Status status={group.status} />
      </div>
      {approval}
      <div className="flex flex-col gap-2">
        <span className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
          <Text variant="subtext">
            {completed} of {planned} installs completed
          </Text>
          {group.startedAt ? (
            <Text variant="subtext" theme="neutral">
              Elapsed{' '}
              <Duration beginTime={group.startedAt} unitDisplay="short" />
            </Text>
          ) : null}
        </span>
        <InstallStatusTiles
          installs={installs}
          variant="rail"
          onSelectInstall={
            onSelectInstall
              ? (install) => {
                  const match = group.installs.find(
                    (item) => item.id === install.id
                  )
                  if (match) onSelectInstall(match)
                }
              : undefined
          }
        />
        <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <InstallStatusCounts installs={installs} showTotal={false} />
        </span>
      </div>
      <div className="flex flex-wrap items-center justify-between gap-3">
        {deploying ? (
          <Text variant="subtext" theme="neutral">
            Currently deploying{' '}
            <Text as="span" family="mono" variant="subtext">
              {deploying.name}
            </Text>
          </Text>
        ) : (
          <span />
        )}
        <span className="flex flex-wrap items-center gap-2">
          <GroupApproveAllButton
            groupName={group.name}
            installs={group.installs}
            onApproved={() => onApproveAll?.(group.id)}
          />
          <Button
            size="sm"
            variant="secondary"
            onClick={() =>
              document.getElementById(`group-details-${group.id}`)?.click()
            }
          >
            View group details
          </Button>
          {cancelRollout}
        </span>
      </div>
    </Card>
  )
}

const buildCauseLabel = (reason?: string) => {
  if (reason === 'config_changed') return 'Config'
  if (reason === 'source_changed') return 'Source'
  if (reason === 'source_and_config') return 'Source and config'
  return ''
}

const buildColumns = (
  onSelectBuild?: (build: TChangedBuildRow) => void
): ColumnDef<TChangedBuildRow>[] => [
  {
    accessorKey: 'name',
    header: 'Component name',
    cell: (info) =>
      info.row.original.href ? (
        <Link href={info.row.original.href} variant="inline">
          {info.getValue() as string}
        </Link>
      ) : (
        <Text variant="body">{info.getValue() as string}</Text>
      ),
  },
  {
    id: 'cause',
    header: 'Cause',
    cell: (info) => (
      <Text variant="body">{buildCauseLabel(info.row.original.changeReason)}</Text>
    ),
  },
  {
    accessorKey: 'status',
    header: 'Status',
    cell: (info) => <Status status={info.getValue() as string} />,
  },
  {
    id: 'details',
    header: '',
    enableSorting: false,
    meta: { className: 'text-right' },
    cell: (info) => {
      const row = info.row.original
      if (onSelectBuild && row.componentId) {
        return (
          <Button
            size="sm"
            variant="secondary"
            onClick={() => onSelectBuild(row)}
          >
            View build
          </Button>
        )
      }
      return row.href ? (
        <Button href={row.href} size="sm" variant="secondary">
          View build
        </Button>
      ) : null
    },
  },
]

const ActiveBuilds = ({
  rows = [],
  isLoading,
  onSelectBuild,
}: {
  rows?: TChangedBuildRow[]
  isLoading?: boolean
  onSelectBuild?: (build: TChangedBuildRow) => void
}) => (
  <Table<TChangedBuildRow>
    columns={buildColumns(onSelectBuild)}
    data={rows}
    isLoading={isLoading && rows.length === 0}
    enableSearch={false}
    enableSorting={false}
    skeletonRows={3}
    emptyStateProps={{ emptyMessage: 'No builds for this run.' }}
  />
)

const GroupColumnHeader = () => (
  <li className={cn('hidden py-2 md:grid', groupColumns)} aria-hidden="true">
    <Text variant="subtext" theme="neutral">
      Group
    </Text>
    <Text variant="subtext" theme="neutral">
      Current config
    </Text>
    <Text variant="subtext" theme="neutral">
      Status
    </Text>
    <Text variant="subtext" theme="neutral">
      Installs
    </Text>
    <span />
  </li>
)

const GroupRow = ({
  group,
  current,
  pending,
  approvedVersion,
  approvedVersionsLoading,
  configChanges,
  configChangesKey,
  onSelectInstall,
  onSelectRunbook,
  onApproveAll,
  cancelRollout,
}: {
  group: TTrackGroup
  current?: boolean
  pending?: boolean
  approvedVersion?: TGroupApprovedVersion
  approvedVersionsLoading?: boolean
  configChanges?: ReactNode
  configChangesKey?: string
  onSelectInstall?: (install: TTrackInstall) => void
  onSelectRunbook?: (install: TTrackInstall, runbook: TTrackRunbook) => void
  onApproveAll?: (groupId: string) => void
  cancelRollout?: ReactNode
}) => {
  const installs = withQueuedInstalls(group.installs, group.plannedCount)

  return (
    <li
      id={groupAnchorId(group.id)}
      className={cn('grid grid-cols-1 py-3', groupColumns)}
      aria-current={current ? 'step' : undefined}
      data-current={current ? 'true' : undefined}
    >
      <span className="flex min-w-0 items-baseline gap-2">
        <Text variant="body" weight="strong" className="min-w-0 truncate">
          {group.name}
        </Text>
        {current ? (
          <Text
            variant="subtext"
            weight="strong"
            theme="info"
            className="shrink-0"
          >
            Current
          </Text>
        ) : null}
      </span>
      <GroupApprovedVersion
        version={approvedVersion}
        isLoading={approvedVersionsLoading}
      />
      <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <Status status={pending ? 'pending' : group.status} />
      </span>
      <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
        {installs.length ? (
          statusSlices(installs).map((slice) => (
            <Status key={slice.status} status={slice.status}>
              <span className="font-normal">
                {slice.count} {installCountLabel[slice.status] ?? slice.label}
              </span>
            </Status>
          ))
        ) : (
          <Text variant="subtext" theme="neutral">
            None
          </Text>
        )}
      </span>
      <GroupDetails
        group={group}
        configChanges={configChanges}
        configChangesKey={configChangesKey}
        onSelectInstall={onSelectInstall}
        onSelectRunbook={onSelectRunbook}
        onApproveAll={onApproveAll}
        cancelRollout={current ? cancelRollout : undefined}
      />
    </li>
  )
}

export const BranchOverview = ({
  hasPlan,
  showInstalls,
  previewMode,
  isLoading,
  rollout,
  changes,
  configChanges,
  configChangesKey,
  groups,
  loadingStages,
  buildRows,
  buildRowsLoading,
  onSelectBuild,
  compositeError,
  approvals,
  runHeaderAction,
  versionLabel,
  approvedVersions,
  approvedVersionsLoading,
  onSelectInstall,
  onSelectRunbook,
  onApproveAll,
  cancelRollout,
}: IBranchOverview) => {
  const currentIndex = groups.findIndex(
    (group) => !isRolloutGroupComplete(group.status)
  )
  const current = currentIndex >= 0 ? groups[currentIndex] : undefined
  const doneGroups = current ? currentIndex : groups.length
  const completed = groups.reduce(
    (sum, group) => sum + completedInstalls(group),
    0
  )
  const total = groups.reduce((sum, group) => sum + installTotal(group), 0)
  const showGroups =
    (showInstalls ?? hasPlan) && !isLoading && groups.length > 0
  const activeStageId = loadingStages?.find(
    (stage) => stage.status !== 'success'
  )?.id
  const fetchCommitStage = loadingStages?.find(
    (stage) => stage.id === 'fetch-commit'
  )
  const commitLoading =
    !!fetchCommitStage &&
    fetchCommitStage.status !== 'success' &&
    fetchCommitStage.status !== 'error' &&
    !rollout?.commit?.sha &&
    !rollout?.sha
  const buildStage = loadingStages?.find(
    (stage) => stage.id === 'build-components'
  )
  const buildComplete = !buildStage || buildStage.status === 'success'
  const [selectedStageId, setSelectedStageId] = useState(activeStageId)
  useEffect(() => {
    setSelectedStageId(activeStageId)
  }, [activeStageId])
  const stageStatus = (id: string) =>
    loadingStages?.find((stage) => stage.id === id)?.status
  const isSelectableStage = (id: string) => {
    const status = stageStatus(id)
    return status != null && status !== 'pending'
  }
  const showConfigChanges =
    selectedStageId === 'app-config' && isSelectableStage('app-config')
  const showBuilds =
    selectedStageId === 'build-components' &&
    isSelectableStage('build-components')
  const selectableStageIds = (
    ['app-config', 'build-components', 'rollout'] as const
  ).filter(isSelectableStage)

  return (
    <div className="flex flex-col gap-8 p-4 md:p-6">
      <div className="flex flex-col gap-4" data-tour="branch.overview">
        <div className="flex flex-col gap-3">
          {rollout ? (
            <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
              {versionLabel ? (
                <Text
                  variant="subtext"
                  theme="neutral"
                  family="mono"
                  className="shrink-0"
                >
                  {versionLabel}
                </Text>
              ) : null}
              {loadingStages?.length ? (
                <OverviewLoadingTrack
                  stages={loadingStages}
                  activeStageId={selectedStageId}
                  selectableStageIds={selectableStageIds}
                  onSelectStage={setSelectedStageId}
                />
              ) : null}
              {rollout.source ? (
                <RunSourceMark source={rollout.source} />
              ) : null}
              {runHeaderAction}
            </div>
          ) : loadingStages?.length ? (
            <div className="flex items-center justify-between gap-4">
              <OverviewLoadingTrack
                stages={loadingStages}
                activeStageId={selectedStageId}
                selectableStageIds={selectableStageIds}
                onSelectStage={setSelectedStageId}
              />
              {runHeaderAction}
            </div>
          ) : isLoading ? (
            <Loading />
          ) : null}

          {rollout ? (
            <Card
              elevation="1"
              className="!flex-row !flex-wrap !items-start !justify-between !gap-4 !p-4"
            >
              {commitLoading ? (
                <div
                  className="flex min-w-0 flex-1 items-center gap-2"
                  role="status"
                  aria-label={waitingOnSource(rollout.source.kind)}
                >
                  <Loading size={14} className="shrink-0 text-cool-grey-400" />
                  <Text variant="subtext" theme="neutral">
                    {waitingOnSource(rollout.source.kind)}
                  </Text>
                </div>
              ) : (
                <RunCommitSummary
                  source={rollout.source}
                  title={rollout.title}
                  sha={rollout.sha}
                  shaUrl={rollout.shaUrl}
                  author={rollout.author}
                  status={rollout.status}
                  commit={rollout.commit}
                  previewMode={rollout.previewMode}
                  baseline={rollout.baseline}
                  runAt={rollout.runAt}
                />
              )}
              {showConfigChanges ? null : (
                <div className="shrink-0">{changes}</div>
              )}
            </Card>
          ) : !isLoading ? (
            <Text variant="subtext" theme="neutral">
              {hasPlan
                ? 'No runs yet. Push a commit or start a run.'
                : 'This branch has no install groups yet. Every install updates at once.'}
            </Text>
          ) : null}

          {compositeError ? <CompositeError error={compositeError} /> : null}
          {previewMode === 'build-only' ? (
            <Banner theme="info">
              This preview will not update any install.
            </Banner>
          ) : null}
          {previewMode === 'plan-only' ? (
            <Banner theme="info">
              This preview will plan the selected install. It will not roll out
              to the branch.
            </Banner>
          ) : null}

          {showConfigChanges ? (
            configChanges ? (
              <Card elevation="1" className="!gap-4 !p-4">
                {configChanges}
              </Card>
            ) : (
              <Text variant="subtext" theme="neutral">
                No config changes for this run.
              </Text>
            )
          ) : null}

          {showBuilds ? (
            <ActiveBuilds
              rows={buildRows}
              isLoading={buildRowsLoading}
              onSelectBuild={onSelectBuild}
            />
          ) : null}
        </div>
        {showConfigChanges || showBuilds
          ? null
          : showGroups &&
              current &&
              (buildComplete || isSelectableStage('rollout')) ? (
          <ActiveGroup
            group={current}
            index={currentIndex}
            total={groups.length}
            approval={approvalFor(approvals, current.name)?.banner}
            onSelectInstall={onSelectInstall}
            onApproveAll={onApproveAll}
            cancelRollout={cancelRollout}
          />
        ) : null}
      </div>

      {showGroups ? (
        <section className="flex flex-col gap-3">
          <div className="flex flex-col gap-2 md:flex-row md:items-center md:gap-4">
            <Text variant="base" weight="strong" className="shrink-0">
              Deployment plan
            </Text>
            <div className="flex min-w-0 flex-1 flex-col gap-2 md:flex-row md:items-center md:gap-4">
              <DeploymentStageRail
                stages={groups.map((group) => ({
                  id: group.id,
                  name: group.name,
                  status: group.status,
                }))}
                currentId={current?.id}
                onSelect={openGroup}
              />
              <Text variant="subtext" theme="neutral" className="shrink-0">
                {doneGroups} of {groups.length} groups · {completed} of {total}{' '}
                installs
              </Text>
            </div>
          </div>
          <ul className="flex flex-col divide-y overflow-hidden rounded-md border">
            <GroupColumnHeader />
            {groups.map((group, index) => (
              <GroupRow
                key={group.id}
                group={group}
                current={group.id === current?.id}
                pending={currentIndex >= 0 && index > currentIndex}
                approvedVersion={
                  approvedVersions?.[group.name.trim().toLowerCase()]
                }
                approvedVersionsLoading={approvedVersionsLoading}
                configChanges={configChanges}
                configChangesKey={configChangesKey}
                onSelectInstall={onSelectInstall}
                onSelectRunbook={onSelectRunbook}
                onApproveAll={onApproveAll}
                cancelRollout={cancelRollout}
              />
            ))}
          </ul>
        </section>
      ) : (showInstalls ?? hasPlan) && !isLoading ? (
        <Text variant="subtext" theme="neutral">
          No install groups in this run yet.
        </Text>
      ) : null}
    </div>
  )
}
