import type { ReactNode } from 'react'
import { CompositeError } from '@/components/common/CompositeError'
import { Link } from '@/components/common/Link'
import type { TCompositeError } from '@/types'
import type { TOverviewStage, TPreviewProgress } from './overview-loading'
import type { TGroupCurrentRun } from './group-current-run'
import type { IGroupPlanApproval } from './RolloutGroupsCard'
import type { TTrackGroup, TTrackInstall, TTrackRunbook } from './RolloutTrack'
import type { TChangedBuildRow } from './changed-builds'
import { type IRunSourceCard } from './RunSourceCard'

export const InstallFailureNotice = ({
  error,
  href,
}: {
  error: TCompositeError
  href?: string
}) => (
  <div className="flex flex-col gap-2">
    <CompositeError error={error} />
    {href ? <Link href={href}>View install workflow</Link> : null}
  </div>
)

export interface TOverviewRollout extends IRunSourceCard {
  id: string
  href: string
  activity?: string
}

export interface IBranchOverview {
  hasPlan: boolean
  showInstalls?: boolean
  showRolloutLink?: boolean
  previewMode?: TPreviewProgress
  isLoading?: boolean
  rollout?: TOverviewRollout
  changes?: ReactNode
  configChanges?: ReactNode
  // Changes when configChanges content changes, so open drawers can refresh.
  configChangesKey?: string
  groups: TTrackGroup[]
  rolloutHref: string
  groupHref: (groupId: string) => string
  loadingStages?: TOverviewStage[]
  buildRows?: TChangedBuildRow[]
  buildRowsLoading?: boolean
  compositeError?: TCompositeError
  approvals?: IGroupPlanApproval[]
  runHeaderAction?: ReactNode
  cancelRollout?: ReactNode
  onSelectInstall?: (install: TTrackInstall) => void
  onSelectRunbook?: (install: TTrackInstall, runbook: TTrackRunbook) => void
  onSelectBuild?: (build: TChangedBuildRow) => void
  onApproveAll?: (groupId: string) => void
  currentRuns?: Record<string, TGroupCurrentRun>
  currentRunsLoading?: boolean
}
