import type { TInstallRole } from '@/lib/ctl-api/installs/get-latest-install-roles'
import type { TNamedIAMPolicy } from '@/lib/ctl-api/installs/get-install-app-permissions-config'
import type { TInstallRoleUsage } from '@/types'

const ACCOUNT = '000000000000'

const role = ({
  id,
  name,
  displayName,
  description,
  type,
  provisioned = true,
  lastUsedAt,
  namedPolicies = [],
}: {
  id: string
  name: string
  displayName: string
  description: string
  type: string
  provisioned?: boolean
  lastUsedAt?: string
  namedPolicies?: string[]
}): TInstallRole => ({
  id: `ir-${id}`,
  install_id: 'inst-1',
  app_role_config_id: `role-${id}`,
  app_role_config: {
    id: `role-${id}`,
    name,
    display_name: displayName,
    description,
    type,
    created_at: '2026-09-01T00:00:00Z',
    named_policy_names: namedPolicies,
    enabled: true,
    arn: provisioned ? `arn:aws:iam::${ACCOUNT}:role/${name}` : '',
    policies: [
      {
        id: `pol-${id}`,
        name: `${name}-inline`,
        contents: btoa(
          JSON.stringify({
            Version: '2012-10-17',
            Statement: [
              {
                Effect: 'Allow',
                Action: ['eks:DescribeCluster', 'ec2:Describe*'],
                Resource: '*',
              },
            ],
          })
        ),
      },
    ],
    permissions_boundary: '',
  },
  enabled: true,
  provisioned,
  role_id: provisioned ? `arn:aws:iam::${ACCOUNT}:role/${name}` : '',
  created_at: '2026-09-01T00:00:00Z',
  last_used_at: lastUsedAt ?? null,
})

export const mockInstallRoles: TInstallRole[] = [
  role({
    id: 'provision',
    name: 'acme-payments-provision',
    displayName: 'Provision role',
    description: 'Creates the sandbox and deploys components.',
    type: 'provision',
    lastUsedAt: '2026-10-05T11:40:00Z',
    namedPolicies: ['logs', 'artifacts'],
  }),
  role({
    id: 'maintenance',
    name: 'acme-payments-maintenance',
    displayName: 'Maintenance role',
    description: 'Runs actions and day-two operations.',
    type: 'maintenance',
    lastUsedAt: '2026-10-04T08:15:00Z',
    namedPolicies: ['logs'],
  }),
  role({
    id: 'deprovision',
    name: 'acme-payments-deprovision',
    displayName: 'Deprovision role',
    description: 'Tears down the install.',
    type: 'deprovision',
  }),
  role({
    id: 'break-glass',
    name: 'acme-payments-break-glass',
    displayName: 'Break glass role',
    description: 'Emergency access, granted by the customer on request.',
    type: 'break_glass',
    provisioned: false,
  }),
]

export const mockNamedPolicies: TNamedIAMPolicy[] = [
  {
    id: 'named-policy-logs',
    name: 'logs',
    policy_name: 'acme-install-logs',
    description: 'Shared CloudWatch Logs access',
    contents: btoa(
      JSON.stringify({
        Version: '2012-10-17',
        Statement: [
          {
            Effect: 'Allow',
            Action: ['logs:CreateLogStream', 'logs:PutLogEvents'],
            Resource: '*',
          },
        ],
      })
    ),
  },
  {
    id: 'named-policy-artifacts',
    name: 'artifacts',
    policy_name: 'acme-install-artifacts',
    contents: btoa(
      JSON.stringify({
        Version: '2012-10-17',
        Statement: [
          {
            Effect: 'Allow',
            Action: ['s3:GetObject'],
            Resource: 'arn:aws:s3:::example-artifacts/*',
          },
        ],
      })
    ),
  },
]

export const mockInstallRoleUsages: TInstallRoleUsage[] = [
  {
    id: 'iru-1',
    install_role_id: 'ir-provision',
    role_name: 'acme-payments-provision',
    workflow_step_id: 'step-1',
    workflow: { id: 'wf-1', name: 'Deploy api', type: 'deploy_components' },
    runner_job: {
      id: 'job-1',
      owner_type: 'install_deploys',
      operation: 'apply-plan',
      created_at: '2026-10-05T11:40:00Z',
      metadata: { component_name: 'api' },
    },
  },
  {
    id: 'iru-2',
    install_role_id: 'ir-provision',
    role_name: 'acme-payments-provision',
    workflow_step_id: 'step-2',
    workflow: { id: 'wf-2', name: 'Reprovision sandbox', type: 'reprovision_sandbox' },
    runner_job: {
      id: 'job-2',
      owner_type: 'install_sandbox_runs',
      operation: 'create-plan',
      created_at: '2026-10-03T16:20:00Z',
      metadata: { sandbox_run_type: 'reprovision' },
    },
  },
] as TInstallRoleUsage[]
