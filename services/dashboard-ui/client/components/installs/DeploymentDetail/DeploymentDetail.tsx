import type { ReactNode } from 'react'
import { Time } from '@/components/common/Time'
import { DetailHeader } from '@/components/layout/DetailHeader'
import {
  DetailPage,
  type TDetailPageVariant,
} from '@/components/layout/DetailPage'
import type { TInstallDeploymentRecord, TNavLink, TWorkflow } from '@/types'
import { humanize } from '@/utils/string-utils'
import { DeploymentMeta, type TDeploymentBranchMeta } from './DeploymentMeta'
import { DeploymentRunStatus, ResourceScopeSummary } from './DeploymentProgress'
import {
  deploymentOutcomes,
  deploymentSteps,
  deploymentTabOrder,
} from './deployment-progress'
import {
  deploymentTabLink,
  type TDeploymentLiveTab,
} from './deployment-live-tabs'

export const DEPLOYMENT_DETAIL_TABS: TNavLink[] = deploymentTabOrder().map(
  (key) => deploymentTabLink(key)
)

interface IDeploymentDetail {
  activeTabIndex?: number
  banners?: ReactNode
  basePath: string
  branch?: TDeploymentBranchMeta
  children: ReactNode
  deployment?: TInstallDeploymentRecord
  search?: string
  tabOrder?: TDeploymentLiveTab[]
  tabs?: TNavLink[]
  variant?: TDetailPageVariant
  workflow: TWorkflow
}

export const DeploymentDetail = ({
  activeTabIndex,
  banners,
  basePath,
  branch,
  children,
  deployment,
  search = '',
  tabOrder,
  tabs,
  variant = 'section',
  workflow,
}: IDeploymentDetail) => {
  const title =
    deployment?.title ||
    workflow?.name ||
    humanize(workflow?.type) ||
    'Deployment'
  const deploymentType = deployment?.type || workflow?.type
  const run = {
    status: workflow?.status?.status ?? deployment?.status ?? 'unknown',
    activity:
      workflow?.status?.status_human_description ?? deployment?.summary ?? '',
    steps: deploymentSteps(workflow),
    outcomes: deploymentOutcomes(deployment, workflow),
  }

  return (
    <DetailPage
      variant={variant}
      className="[&>.tab-nav]:gap-2 md:[&>.tab-nav]:gap-6 [&>.tab-nav>a]:px-1 md:[&>.tab-nav>a]:px-3"
      header={
        <DetailHeader
          backLink={false}
          title={title}
          description={run.status === 'error' ? undefined : run.activity}
          status={<DeploymentRunStatus run={run} />}
          id={workflow?.id}
          identity={
            <Time
              time={deployment?.created_at || workflow?.created_at}
              format="relative"
              variant="subtext"
              theme="info"
            />
          }
          metadata={
            deploymentType || branch ? (
              <DeploymentMeta type={deploymentType} branch={branch} />
            ) : undefined
          }
        >
          <ResourceScopeSummary run={run} />
        </DetailHeader>
      }
      banners={banners}
      tabNav={{
        activeIndex: activeTabIndex,
        basePath,
        tabs: (
          tabs ??
          (tabOrder ?? deploymentTabOrder(workflow?.type)).map((key) =>
            deploymentTabLink(key)
          )
        ).map((tab) => ({
          ...tab,
          path: search
            ? `${tab.path === '/' ? '' : tab.path}${search}`
            : tab.path,
        })),
      }}
    >
      {children}
    </DetailPage>
  )
}
