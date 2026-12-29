export default {
  title: 'Features / Stacks / Install stack config',
}

import { Button } from '@/components/common/Button'
import { InstallStackConfig } from './InstallStackConfig'

export const Loading = () => (
  <InstallStackConfig
    actions={<Button variant="secondary">Edit overrides</Button>}
    isLoading
  />
)

export const Empty = () => (
  <InstallStackConfig
    actions={<Button variant="secondary">Edit overrides</Button>}
  />
)

export const WithConfig = () => (
  <InstallStackConfig
    actions={<Button variant="secondary">Edit overrides</Button>}
    hasConfig
    stackType="aws-eks"
    stackName="acme-platform"
    effectiveRunnerURL="https://example.com/runner.tf"
    isRunnerOverridden
    effectiveVpcURL="https://example.com/vpc.tf"
    effectiveStacks={[
      {
        name: 'logging',
        index: 0,
        template_url: 'https://example.com/logging.tf',
        parameters: { region: 'us-west-2' },
        _status: 'default',
      },
      {
        name: 'monitoring',
        index: 1,
        template_url: 'https://example.com/monitoring.tf',
        parameters: {},
        _status: 'overridden',
      },
    ]}
  />
)
