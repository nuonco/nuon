import { Navigate } from 'react-router'
import {
  deploymentTabLink,
  deploymentTabOrderWithLive,
} from '@/components/installs/DeploymentDetail/deployment-live-tabs'
import { deploymentTabOrder } from '@/components/installs/DeploymentDetail/deployment-progress'
import { useOrgFeatureFlag } from '@/hooks/use-org-feature-flag'
import { useWorkflow } from '@/hooks/use-workflow'

export const DeploymentDefaultTab = () => {
  const { workflow } = useWorkflow()
  const live = useOrgFeatureFlag('deployment-live-view')
  const tab = (
    live
      ? deploymentTabOrderWithLive(workflow?.type, workflow?.status?.status)
      : deploymentTabOrder(workflow?.type)
  )[0]
  return <Navigate to={deploymentTabLink(tab).path.slice(1)} replace />
}
