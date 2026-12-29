export default {
  title: 'Features / Actions / Install action detail',
}

import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { InstallActionDetail } from './InstallActionDetail'

export const Loading = () => <InstallActionDetail isLoading title="Deploy" />

export const WithSteps = () => (
  <InstallActionDetail
    title="Deploy"
    actionWorkflowId="awf-1"
    kubeConfigEnabled
    timeout={600000000000}
    actionImage="acme/deploy:1.0.0"
    hasManualTrigger
    manualRunButton={
      <Button variant="primary">
        Run action
        <Icon variant="PlayIcon" />
      </Button>
    }
    steps={[
      {
        id: 'step-1',
        name: 'Apply',
        idx: 0,
      },
      {
        id: 'step-2',
        name: 'Verify',
        idx: 1,
      },
    ]}
  />
)
