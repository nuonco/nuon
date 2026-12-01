import { Navigate } from 'react-router'
import { DeploymentLiveView } from '@/components/installs/DeploymentLiveView'
import {
  DEPLOYMENT_TABS,
  deploymentTabOrder,
} from '@/components/installs/DeploymentDetail/deployment-progress'
import { PageTitle } from '@/components/navigation/PageTitle'
import { useInstallPage } from '@/hooks/use-install-path'
import { useOrgFeatureFlag } from '@/hooks/use-org-feature-flag'
import { useWorkflow } from '@/hooks/use-workflow'
import { humanize } from '@/utils/string-utils'

export const DeploymentLiveTab = () => {
  const live = useOrgFeatureFlag('deployment-live-view')
  const { install } = useInstallPage()
  const { workflow } = useWorkflow()
  const title = workflow?.name || humanize(workflow?.type) || 'Deployment'
  const fallback = deploymentTabOrder(workflow?.type)[0]

  return (
    <>
      <PageTitle segments={[title, install?.name]} />
      {live ? (
        <DeploymentLiveView />
      ) : (
        <Navigate to={DEPLOYMENT_TABS[fallback].path.slice(1)} replace />
      )}
    </>
  )
}
