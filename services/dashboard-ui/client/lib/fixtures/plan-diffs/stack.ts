import type { TInstallStackVersion } from '@/types'

const encode = (value: unknown) => btoa(JSON.stringify(value))

const hoursAgo = (hours: number) =>
  new Date(Date.now() - hours * 3_600_000).toISOString()

const baseTemplate = {
  AWSTemplateFormatVersion: '2010-09-09',
  Description: 'acme install stack',
  Parameters: {
    InstallID: { Type: 'String', Default: 'inl1a2b3c4d5e6f7g8h9i0j' },
    VpcCidr: { Type: 'String', Default: '10.0.0.0/16' },
  },
  Resources: {
    RunnerRole: {
      Type: 'AWS::IAM::Role',
      Properties: {
        RoleName: 'acme-runner',
        ManagedPolicyArns: ['arn:aws:iam::aws:policy/ReadOnlyAccess'],
      },
    },
    RunnerInstance: {
      Type: 'AWS::EC2::Instance',
      Properties: { InstanceType: 't3a.medium' },
    },
  },
  Outputs: {
    RunnerRoleArn: { Value: { 'Fn::GetAtt': ['RunnerRole', 'Arn'] } },
  },
}

const nextTemplate = {
  ...baseTemplate,
  Parameters: {
    ...baseTemplate.Parameters,
    EnableNatGateway: { Type: 'String', Default: 'true' },
  },
  Resources: {
    ...baseTemplate.Resources,
    RunnerInstance: {
      Type: 'AWS::EC2::Instance',
      Properties: { InstanceType: 't3a.large' },
    },
    MaintenanceRole: {
      Type: 'AWS::IAM::Role',
      Properties: {
        RoleName: 'acme-maintenance',
        ManagedPolicyArns: ['arn:aws:iam::aws:policy/PowerUserAccess'],
      },
    },
  },
}

const tfvars = (inputs: string, secrets: string) =>
  JSON.stringify({
    inputs_tfvars: inputs,
    provider_tfvars: 'region = "us-east-1"\n',
    secrets_tfvars: secrets,
  })

const status = (value: string, hours: number) => ({
  status: value,
  history: [{ status: value, created_at_ts: Date.now() - hours * 3_600_000 }],
})

export const appliedStackVersion = {
  id: 'isvappliedabc123def456ghi',
  install_id: 'inl1a2b3c4d5e6f7g8h9i0j',
  app_config_id: 'apc0a1b2c3d4e5f6g7h8i9j',
  created_at: hoursAgo(72),
  updated_at: hoursAgo(70),
  composite_status: status('active', 70),
  contents: encode(baseTemplate),
  terraform_contents: tfvars(
    'vpc_cidr      = "10.0.0.0/16"\ninstance_type = "t3a.medium"\n',
    'api_key = "{{ .nuon.secrets.api_key }}"\n'
  ),
  runs: [
    {
      id: 'isrrun0a1b2c3d4e5f6g7h8',
      created_at: hoursAgo(70),
      run_type: 'workflow-run',
      data: { runner_role_arn: 'arn:aws:iam::123456789012:role/acme-runner' },
    },
  ],
} as TInstallStackVersion

export const pendingStackVersion = {
  id: 'isvpendingxyz789uvw456rst',
  install_id: 'inl1a2b3c4d5e6f7g8h9i0j',
  app_config_id: 'apc9z8y7x6w5v4u3t2s1r0q',
  created_at: hoursAgo(1),
  updated_at: hoursAgo(1),
  composite_status: status('awaiting-user-run', 1),
  contents: encode(nextTemplate),
  terraform_contents: tfvars(
    'vpc_cidr           = "10.0.0.0/16"\ninstance_type      = "t3a.large"\nenable_nat_gateway = true\n',
    'api_key = "{{ .nuon.secrets.api_key }}"\n'
  ),
  runs: [],
} as TInstallStackVersion

export const unchangedPendingStackVersion = {
  ...pendingStackVersion,
  contents: appliedStackVersion.contents,
  terraform_contents: appliedStackVersion.terraform_contents,
} as TInstallStackVersion

export const templateOnlyPendingStackVersion = {
  ...pendingStackVersion,
  terraform_contents: appliedStackVersion.terraform_contents,
} as TInstallStackVersion

export const customStackAppliedVersion = {
  ...appliedStackVersion,
  custom_stacks_template_url: 'https://example.com/acme/custom-stack.json',
  custom_stacks_input_parameters_map: {
    ClusterName: 'acme-prod',
    NodeCount: '3',
  },
  custom_stacks_output_map: { ClusterArn: 'cluster_arn' },
} as unknown as TInstallStackVersion

export const customStackPendingVersion = {
  ...pendingStackVersion,
  custom_stacks_template_url: 'https://example.com/acme/custom-stack.json',
  custom_stacks_input_parameters_map: {
    ClusterName: 'acme-prod',
    NodeCount: '5',
    EnableLogging: 'true',
  },
  custom_stacks_output_map: { ClusterArn: 'cluster_arn' },
} as unknown as TInstallStackVersion

// Newest first, as ctl-api returns them.
export const stackVersionHistory = [
  pendingStackVersion,
  {
    ...appliedStackVersion,
    id: 'isvexpired000aaa111bbb222',
    composite_status: status('expired', 24),
    runs: [],
  },
  appliedStackVersion,
  {
    ...appliedStackVersion,
    id: 'isvoutdated333ccc444ddd55',
    composite_status: status('outdated', 120),
  },
] as TInstallStackVersion[]
