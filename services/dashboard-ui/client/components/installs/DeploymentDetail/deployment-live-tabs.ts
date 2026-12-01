import type { TNavLink } from '@/types'
import {
  ACTIVE_DEPLOYMENT_STATUSES,
  DEPLOYMENT_TABS,
  deploymentTabOrder,
  type TDeploymentTab,
} from './deployment-progress'

export const DEPLOYMENT_LIVE_TAB: TNavLink = {
  path: '/live',
  text: 'Live view',
}

export type TDeploymentLiveTab = TDeploymentTab | 'live'

export const isDeploymentRunning = (status?: string) =>
  ACTIVE_DEPLOYMENT_STATUSES.has(status ?? '')

export const deploymentTabOrderWithLive = (
  type?: string,
  status?: string
): TDeploymentLiveTab[] => {
  const order = deploymentTabOrder(type)
  if (isDeploymentRunning(status)) return ['live', ...order]
  return ['changes', ...order.filter((tab) => tab !== 'changes'), 'live']
}

export const deploymentTabLink = (key: TDeploymentLiveTab): TNavLink =>
  key === 'live' ? DEPLOYMENT_LIVE_TAB : DEPLOYMENT_TABS[key]
