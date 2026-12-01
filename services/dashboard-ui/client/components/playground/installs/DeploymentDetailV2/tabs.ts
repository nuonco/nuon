import {
  DEPLOYMENT_TABS,
  type TDeploymentTab,
} from '@/components/installs/DeploymentDetail/deployment-progress'
import {
  DEPLOYMENT_LIVE_TAB,
  deploymentTabOrderWithLive,
  isDeploymentRunning,
} from '@/components/installs/DeploymentDetail/deployment-live-tabs'
import type { TNavLink, TWorkflow } from '@/types'

export type TDeploymentV2Tab = TDeploymentTab | 'live'

export const DEPLOYMENT_V2_TABS: Record<TDeploymentV2Tab, TNavLink> = {
  ...DEPLOYMENT_TABS,
  live: DEPLOYMENT_LIVE_TAB,
}

export const isWorkflowRunning = (workflow?: TWorkflow) =>
  isDeploymentRunning(workflow?.status?.status)

export const deploymentV2TabOrder = (workflow?: TWorkflow) =>
  deploymentTabOrderWithLive(workflow?.type, workflow?.status?.status)

export const deploymentV2Tabs = (workflow?: TWorkflow): TNavLink[] =>
  deploymentV2TabOrder(workflow).map((key) => DEPLOYMENT_V2_TABS[key])
