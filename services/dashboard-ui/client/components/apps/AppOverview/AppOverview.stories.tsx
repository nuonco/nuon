export default {
  title: 'Features / Apps / App overview',
}

import { AppOverview } from './AppOverview'
import type { TAppConfig } from '@/types'

const mockAppConfig = {
  input: {
    input_groups: [
      {
        id: 'group-general',
        display_name: 'General settings',
        description: 'Core application configuration',
        input_ids: ['input-1'],
      },
    ],
    inputs: [
      {
        id: 'input-1',
        name: 'app_name',
        display_name: 'Application name',
        description: 'The name of the application',
        default: 'acme-payments',
        required: true,
        sensitive: false,
        source: 'vendor',
        group_id: 'group-general',
      },
    ],
  },
  sandbox: {
    terraform_version: '1.5.7',
    public_git_vcs_config: {
      repo: 'https://github.com/acme/sandbox-config',
      branch: 'main',
      root: '/terraform',
    },
    variables: {
      instance_type: 't3.small',
    },
    operation_roles: {},
  },
  runner: {
    env_vars: {
      LOG_LEVEL: 'info',
    },
  },
  stack: {
    env_vars: {
      REGION: 'us-east-1',
    },
  },
  kubernetes_contexts: {
    contexts: [
      {
        name: 'primary',
        component_name: 'cluster',
      },
    ],
  },
} as unknown as TAppConfig

export const Loading = () => <AppOverview isLoading />

export const Empty = () => <AppOverview appConfig={{} as TAppConfig} />

export const Populated = () => <AppOverview appConfig={mockAppConfig} />
