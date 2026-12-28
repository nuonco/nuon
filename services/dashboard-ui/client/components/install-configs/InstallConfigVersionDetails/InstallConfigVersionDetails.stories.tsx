import { PanelStory } from '@/components/__stories__/helpers'
import { InstallConfigVersionDetails } from './InstallConfigVersionDetails'
import type { TConfigDiffNode, TInstallConfigVersion } from '@/types'

export default {
  title: 'Features / Installs / Configs / Version details',
}

const mockVersion = {
  id: 'icv-3',
  created_at: new Date(Date.now() - 3600000).toISOString(),
  created: false,
  file_path: 'installs/payments.toml',
  status: { status: 'active' },
  install_config_sync: {
    triggered_by: 'vcs-webhook',
    vcs_connection_commit: {
      sha: 'f00ba12345678',
      message: 'Promote payments to production sizing and auto-approve',
      author_name: 'Jane Doe',
    },
  },
} as unknown as TInstallConfigVersion

const realisticDiff = {
  key: 'payments',
  children: [
    {
      key: 'app_branch',
      diff: { op: 'change', diff: "'preview' -> 'main'" },
    },
    {
      key: 'approval_option',
      diff: { op: 'change', diff: "'prompt' -> 'approve-all'" },
    },
    {
      key: 'cloud_connection',
      diff: { op: 'change', diff: "'demo-aws' -> 'payments-prod'" },
    },
    {
      key: 'labels',
      children: [
        { key: 'env', diff: { op: 'change', diff: "'staging' -> 'production'" } },
        { key: 'tier', diff: { op: 'add', diff: "'' -> 'gold'" } },
      ],
    },
    {
      key: 'aws_account',
      children: [
        {
          key: 'region',
          diff: { op: 'change', diff: "'us-east-1' -> 'us-west-2'" },
        },
      ],
    },
    {
      key: 'inputs',
      children: [
        {
          key: 'instance_type',
          diff: { op: 'change', diff: "'t3a.small' -> 't3a.large'" },
        },
        {
          key: 'domain',
          diff: {
            op: 'change',
            diff: "'payments.staging.example.com' -> 'payments.example.com'",
          },
        },
        {
          key: 'debug_mode',
          diff: { op: 'change', diff: "'true' -> 'false'" },
        },
        {
          key: 'enable_observability',
          diff: { op: 'add', diff: "'' -> 'true'" },
        },
        {
          key: 'legacy_webhook_url',
          diff: {
            op: 'remove',
            diff: "'https://hooks.example.com/payments-staging' -> ''",
          },
        },
      ],
    },
    {
      key: 'stack_overrides',
      children: [
        {
          key: 'runner_image_auto_update',
          diff: { op: 'change', diff: "'false' -> 'true'" },
        },
        {
          key: 'runner_image_id',
          diff: { op: 'remove', diff: "'ami-0abcdef1234567890' -> ''" },
        },
      ],
    },
  ],
} as unknown as TConfigDiffNode

export const Default = () => (
  <PanelStory>
    <InstallConfigVersionDetails version={mockVersion} diff={realisticDiff} />
  </PanelStory>
)

export const DiffLoading = () => (
  <PanelStory>
    <InstallConfigVersionDetails version={mockVersion} isDiffLoading />
  </PanelStory>
)

export const NoDiff = () => (
  <PanelStory>
    <InstallConfigVersionDetails version={mockVersion} />
  </PanelStory>
)

export const EmptyChanges = () => (
  <PanelStory>
    <InstallConfigVersionDetails
      version={mockVersion}
      diff={{ key: 'payments', children: [] } as unknown as TConfigDiffNode}
    />
  </PanelStory>
)
