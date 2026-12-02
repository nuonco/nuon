export default {
  title: 'Features / Workflows / Step details / Policy counts badge',
}

import { PolicyCountsBadge } from './PolicyCountsBadge'
import type { TWorkflowStep } from '@/types'

const warningStep = {
  id: 'step-warn',
  status: {
    status: 'success',
    metadata: {
      warn_violations: [
        {
          policy_id: 'pol-public-endpoint',
          message:
            "EKS cluster 'module.eks.aws_eks_cluster.this[0]' has public endpoint access enabled - ensure this is intentional for demo/development environments",
          severity: 'warn',
        },
      ],
      passed_policy_ids: ['pol-tags', 'pol-region'],
    },
  },
} as TWorkflowStep

const violationStep = {
  id: 'step-deny',
  status: {
    status: 'error',
    metadata: {
      deny_violations: [
        {
          policy_id: 'pol-public-read',
          message:
            "S3 bucket 'module.storage.aws_s3_bucket.artifacts[0]' must not allow public read access - set 'block_public_acls' and 'restrict_public_buckets' to true before this can be applied",
          severity: 'deny',
        },
        {
          policy_id: 'pol-encryption',
          message:
            "EBS volume 'module.eks.aws_ebs_volume.data' is not encrypted at rest - all persistent volumes must use a customer-managed KMS key per the security baseline",
          severity: 'deny',
        },
      ],
      warn_violations: [
        {
          policy_id: 'pol-public-endpoint',
          message:
            "EKS cluster 'module.eks.aws_eks_cluster.this[0]' has public endpoint access enabled - ensure this is intentional for demo/development environments",
          severity: 'warn',
        },
      ],
    },
  },
} as TWorkflowStep

const WARNING_RESOURCES = [
  'aws_s3_bucket.assets',
  'aws_s3_bucket.logs',
  'aws_security_group.api',
  'aws_security_group.worker',
  'aws_db_instance.acme',
  'aws_eks_node_group.default',
  'aws_iam_role.runner',
  'aws_lb.ingress',
  'aws_cloudwatch_log_group.api',
  'aws_kms_key.data',
  'aws_ebs_volume.cache',
  'aws_elasticache_cluster.sessions',
  'aws_sqs_queue.jobs',
  'aws_lambda_function.webhooks',
  'aws_ecr_repository.acme_api',
  'aws_route53_record.api',
  'aws_iam_policy.deploy',
  'aws_vpc_endpoint.s3',
]

const manyWarningsStep = {
  id: 'step-many-warn',
  status: {
    status: 'approval-awaiting',
    metadata: {
      warn_violations: WARNING_RESOURCES.map((resource, index) => ({
        policy_id: `pol-acme-${index + 1}`,
        message: `'module.acme.${resource}' is missing the required cost-center tag - add it before the next audit`,
        severity: 'warn',
      })),
    },
  },
} as TWorkflowStep

const passedStep = {
  id: 'step-passed',
  status: {
    status: 'success',
    metadata: {
      passed_policy_ids: ['pol-tags', 'pol-region', 'pol-cost'],
    },
  },
} as TWorkflowStep

const noPolicyStep = {
  id: 'step-none',
} as TWorkflowStep

const Center = ({ children }: { children: React.ReactNode }) => (
  <div className="flex min-h-[60vh] items-center justify-center">
    {children}
  </div>
)

export const SingleWarning = () => (
  <Center>
    <PolicyCountsBadge step={warningStep} />
  </Center>
)

export const DenyAndWarn = () => (
  <Center>
    <PolicyCountsBadge step={violationStep} />
  </Center>
)

export const ManyWarnings = () => (
  <Center>
    <PolicyCountsBadge step={manyWarningsStep} />
  </Center>
)

export const Passed = () => (
  <Center>
    <PolicyCountsBadge step={passedStep} />
  </Center>
)

export const NoPolicy = () => (
  <Center>
    <PolicyCountsBadge step={noPolicyStep} />
  </Center>
)
