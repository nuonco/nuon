export default {
  title: 'Features / Installs / New install header',
}

import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { BranchRunCommit } from '@/components/branches/BranchRunCommit'
import { InstallStatusSummary } from '@/components/installs/InstallStatusSummary/InstallStatusSummary'
import { NewInstallHeader } from './NewInstallHeader'

const orgId = 'org-1'

const mockInstall = {
  id: 'inst-1',
  org_id: orgId,
  app_id: 'app-1',
  app: { id: 'app-1', name: 'payments' },
  app_branch: { id: 'brnch-1', name: 'main' },
  name: 'acme-production',
  created_at: '2026-06-01T12:00:00Z',
  updated_at: '2026-09-20T18:04:00Z',
  cloud_platform: 'aws',
  aws_account: { region: 'us-west-2' },
  labels: { env: 'production', team: 'platform' },
  metadata: { managed_by: 'nuon/cli/install-config' },
  runner_id: 'runner-1',
  runner_type: 'aws',
  runner_status: 'active',
  sandbox_status: 'active',
  composite_component_status: 'active',
  composite_health_status: 'active',
  drifted_objects: [],
  install_components: [],
  install_sandbox_runs: [],
} as any

const branchAction = (
  <Button
    variant="icon"
    size="xs"
    aria-label="Change app branch"
    tooltipProps={{ tipContent: 'Change app branch' }}
  >
    <Icon variant="PencilSimpleLineIcon" size={12} />
  </Button>
)

const groupAction = (
  <Button
    variant="icon"
    size="xs"
    aria-label="Change install group"
    tooltipProps={{ tipContent: 'Change install group' }}
  >
    <Icon variant="PencilSimpleLineIcon" size={12} />
  </Button>
)

const settingsAction = (
  <Button variant="secondary" aria-label="Install settings">
    <Icon variant="GearIcon" size={16} />
  </Button>
)

export const Default = () => (
  <NewInstallHeader
    install={mockInstall}
    orgId={orgId}
    groupName="default"
    groupAction={groupAction}
    branchAction={branchAction}
    latestCommit={
      <BranchRunCommit
        displayVariant="inline"
        href="#"
        message="Update production configuration"
        author="developer"
        sha="a1b2c3d4e5f6"
        createdAt="2026-09-20T18:04:00Z"
        showStatus={false}
      />
    }
    settingsAction={settingsAction}
    statuses={
      <InstallStatusSummary
        status={{
          deployments: {
            status: 'active',
            status_human_description: 'All deployed',
          },
          resources: {
            status: 'healthy',
            status_human_description: 'All healthy',
          },
          health_checks: {
            status: 'healthy',
            status_human_description: 'All healthy',
          },
        }}
      />
    }
  />
)

export const UnappliedBranchRun = () => (
  <NewInstallHeader
    install={mockInstall}
    orgId={orgId}
    groupName="default"
    groupAction={groupAction}
    branchAction={branchAction}
    latestCommit={
      <BranchRunCommit
        displayVariant="inline"
        href="#"
        message="Add retry budget to the checkout worker"
        author="developer"
        sha="f6e5d4c3b2a1"
        createdAt="2026-09-22T09:12:00Z"
        showStatus={false}
      />
    }
    latestCommitLabel="Desired commit"
    settingsAction={settingsAction}
    statuses={
      <InstallStatusSummary
        status={{
          deployments: {
            status: 'active',
            status_human_description: 'All deployed',
          },
          resources: {
            status: 'healthy',
            status_human_description: 'All healthy',
          },
          health_checks: {
            status: 'healthy',
            status_human_description: 'All healthy',
          },
        }}
      />
    }
  />
)

export const CommitLoading = () => (
  <NewInstallHeader
    install={mockInstall}
    orgId={orgId}
    groupName="default"
    groupAction={groupAction}
    branchAction={branchAction}
    latestCommitLoading
    settingsAction={settingsAction}
    statuses={
      <InstallStatusSummary
        status={{
          deployments: {
            status: 'active',
            status_human_description: 'All deployed',
          },
          resources: {
            status: 'healthy',
            status_human_description: 'All healthy',
          },
          health_checks: {
            status: 'healthy',
            status_human_description: 'All healthy',
          },
        }}
      />
    }
  />
)

export const ManagedByDashboard = () => (
  <NewInstallHeader
    install={{ ...mockInstall, metadata: { managed_by: 'nuon/dashboard' } }}
    orgId={orgId}
    groupName="default"
    groupAction={groupAction}
    branchAction={branchAction}
    settingsAction={settingsAction}
    statuses={
      <InstallStatusSummary
        status={{
          deployments: {
            status: 'active',
            status_human_description: 'All deployed',
          },
          resources: {
            status: 'healthy',
            status_human_description: 'All healthy',
          },
          health_checks: {
            status: 'healthy',
            status_human_description: 'All healthy',
          },
        }}
      />
    }
  />
)

export const WithDriftAndNoLabels = () => {
  const install = {
    ...mockInstall,
    labels: {},
    composite_component_status: 'error',
    composite_health_status: 'degraded',
    drifted_objects: [
      {
        resource_id: 'ic-1',
        resource_type: 'install_component',
        resource_name: 'api',
        drift_check_workflow_id: 'wkfl-1',
      },
    ],
  }

  return (
    <NewInstallHeader
      install={install}
      orgId={orgId}
      groupName="default"
      groupAction={groupAction}
      branchAction={branchAction}
      settingsAction={settingsAction}
      statuses={
        <InstallStatusSummary
          status={{
            deployments: {
              status: 'error',
              status_human_description: '1 deployment failed',
            },
            resources: {
              status: 'healthy',
              status_human_description: 'All healthy',
            },
            health_checks: {
              status: 'degraded',
              status_human_description: 'Degraded',
            },
          }}
        />
      }
    />
  )
}
