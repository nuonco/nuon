export type TScriptLevel = 'info' | 'warn' | 'error'

export interface IScriptLine {
  level: TScriptLevel
  text: string
}

export type TScriptApproval =
  | 'terraform_plan'
  | 'helm_approval'
  | 'kubernetes_manifest_approval'

export interface IScriptStep {
  id: string
  name: string
  componentName?: string
  targetType?: string
  execution?: 'system' | 'user'
  service?: string
  approval?: TScriptApproval
  prompt?: boolean
  changes?: { create: number; update: number; delete: number; noop: number }
  policy?: { warnings?: string[]; skipped?: string[] }
  failAttempts?: number
  awaitAction?: boolean
  failureLines?: IScriptLine[]
  failureDescription?: string
  runningDescription?: string
  description?: string
  ticks?: number
  batch?: number
  lines: IScriptLine[]
}

const info = (text: string): IScriptLine => ({ level: 'info', text })
const warn = (text: string): IScriptLine => ({ level: 'warn', text })
const error = (text: string): IScriptLine => ({ level: 'error', text })

const BULK_BATCH = 15

const job = (lines: IScriptLine[]): IScriptLine[] => [
  info('claiming job token'),
  info('creating job execution'),
  info('getting job handler'),
  info('executing job step initializing'),
  info('step was completed successfully'),
  info('executing job step fetching'),
  info('step was completed successfully'),
  ...lines,
  info('executing job step outputs'),
  info('step was completed successfully'),
  info('executing job step cleanup'),
  info('step was completed successfully'),
]

const refresh = (prefix: string, kind: string, count: number) =>
  Array.from({ length: count }, (_, index) =>
    info(
      `${prefix}.${kind}[${index}]: Refreshing state... [id=${kind.split('_').at(-1)}-${String(index + 1).padStart(6, '0')}]`
    )
  )

const systemStep = (
  id: string,
  name: string,
  description: string,
  ticks = 2
): IScriptStep => ({ id, name, description, ticks, lines: [] })

const runnerHealthy = (id: string, ticks: number): IScriptStep => ({
  id,
  name: 'runner healthy',
  targetType: 'runners',
  runningDescription: 'Waiting for the runner to report healthy',
  description: 'Runner is healthy',
  ticks,
  lines: [],
})

const imageSync = (name: string, layers: number): IScriptStep => ({
  id: `run-sync-${name}`,
  name: `sync ${name}`,
  componentName: name,
  targetType: 'install_deploys',
  service: 'runner.oci-sync',
  lines: job([
    info('executing job step syncing'),
    info(`resolving tag for ${name}`),
    ...Array.from({ length: layers }, (_, index) =>
      info(`copying layer ${index + 1} of ${layers}`)
    ),
    info('copying image manifest'),
    info(`image synced to install registry`),
    info('step was completed successfully'),
  ]),
})

const helmPlan = (
  name: string,
  changes: NonNullable<IScriptStep['changes']>,
  prompt = false,
  policy?: IScriptStep['policy']
): IScriptStep => ({
  id: `run-${name}-plan`,
  name: `sync and plan ${name}`,
  componentName: name,
  targetType: 'install_deploys',
  service: 'runner.helm',
  approval: 'helm_approval',
  prompt,
  changes,
  policy,
  lines: job([
    info('executing job step planning'),
    info(`rendering chart values for ${name}`),
    info(`running helm diff against release ${name}`),
    info(`default, ${name}, Deployment (apps) has changed`),
    info(`default, ${name}-config, ConfigMap (v1) has changed`),
    info(
      `plan complete: ${changes.create} to create, ${changes.update} to update, ${changes.delete} to delete`
    ),
    info('step was completed successfully'),
  ]),
})

const helmApply = (
  name: string,
  failure?: Pick<
    IScriptStep,
    'failAttempts' | 'awaitAction' | 'failureLines' | 'failureDescription'
  >,
  resources = 0
): IScriptStep => ({
  id: `run-${name}-apply`,
  name: `apply ${name}`,
  componentName: name,
  targetType: 'install_deploys',
  service: 'runner.helm',
  batch: resources ? BULK_BATCH : undefined,
  ...failure,
  lines: job([
    info('executing job step applying'),
    info(`starting helm upgrade for ${name}`),
    ...Array.from({ length: resources }, (_, index) =>
      info(`${name}: applied resource ${index + 1} of ${resources}`)
    ),
    info(`${name}: waiting for rollout`),
    info(`${name}: 1 of 3 replicas updated`),
    info(`${name}: 2 of 3 replicas updated`),
    info(`${name}: 3 of 3 replicas updated`),
    info('release upgraded'),
    info('step was completed successfully'),
  ]),
})

const terraformPlan = (
  name: string,
  changes: NonNullable<IScriptStep['changes']>,
  prompt = false,
  policy?: IScriptStep['policy']
): IScriptStep => ({
  id: `run-${name}-plan`,
  name: `sync and plan ${name}`,
  componentName: name,
  targetType: 'install_deploys',
  service: 'runner.terraform',
  approval: 'terraform_plan',
  prompt,
  changes,
  policy,
  batch: BULK_BATCH,
  lines: job([
    info('executing job step planning'),
    info('Initializing the backend...'),
    info('Initializing provider plugins...'),
    info('Terraform has been successfully initialized!'),
    ...refresh(`module.${name}`, 'aws_security_group_rule', 40),
    ...refresh(`module.${name}`, 'aws_db_parameter_group', 20),
    warn(`Argument is deprecated: use aws_db_instance.${name}.db_name instead`),
    info(
      `Plan: ${changes.create} to add, ${changes.update} to change, ${changes.delete} to destroy.`
    ),
    info('step was completed successfully'),
  ]),
})

const terraformApply = (name: string): IScriptStep => ({
  id: `run-${name}-apply`,
  name: `apply ${name}`,
  componentName: name,
  targetType: 'install_deploys',
  service: 'runner.terraform',
  batch: BULK_BATCH,
  lines: job([
    info('executing job step applying'),
    ...Array.from({ length: 60 }, (_, index) =>
      info(
        `module.${name}.aws_security_group_rule.ingress[${index}]: Modifications complete after 1s`
      )
    ),
    info(`aws_db_instance.${name}: Still modifying... [10s elapsed]`),
    info(`aws_db_instance.${name}: Still modifying... [20s elapsed]`),
    info(`aws_db_instance.${name}: Modifications complete after 24s`),
    info('Apply complete! Resources: 1 added, 3 changed, 0 destroyed.'),
    info('step was completed successfully'),
  ]),
})

const manifestPlan = (
  name: string,
  changes: NonNullable<IScriptStep['changes']>
): IScriptStep => ({
  id: `run-${name}-plan`,
  name: `sync and plan ${name}`,
  componentName: name,
  targetType: 'install_deploys',
  service: 'runner.kubernetes-manifest',
  approval: 'kubernetes_manifest_approval',
  changes,
  lines: job([
    info('executing job step planning'),
    info(`building kustomization for ${name}`),
    info(
      `diffing ${changes.create + changes.update} objects against the cluster`
    ),
    info('step was completed successfully'),
  ]),
})

const manifestApply = (
  name: string,
  failure?: Pick<
    IScriptStep,
    'failAttempts' | 'awaitAction' | 'failureLines' | 'failureDescription'
  >
): IScriptStep => ({
  id: `run-${name}-apply`,
  name: `apply ${name}`,
  componentName: name,
  targetType: 'install_deploys',
  service: 'runner.kubernetes-manifest',
  ...failure,
  lines: job([
    info('executing job step applying'),
    info(`applying ${name} manifests`),
    info(`ingress.networking.k8s.io/${name} configured`),
    info(`service/${name} unchanged`),
    info('step was completed successfully'),
  ]),
})

const actionRun = (action: string, trigger: string): IScriptStep => ({
  id: `run-action-${action}-${trigger}`,
  name: `${action} Action Run (${trigger})`,
  targetType: 'install_action_workflow_runs',
  service: 'runner.actions',
  lines: job([
    info('executing job step running'),
    info(`running step 1 of 2: check ${action} prerequisites`),
    info('prerequisites ok'),
    info(`running step 2 of 2: ${action}`),
    info(`${action} completed`),
    info('step was completed successfully'),
  ]),
})

export const RUN_SCRIPT: IScriptStep[] = [
  systemStep(
    'run-runner-account',
    'reprovision runner service account',
    'Runner service account reprovisioned'
  ),
  {
    id: 'run-generate-stack',
    name: 'generate install stack',
    targetType: 'install_stack_versions',
    description: 'Install stack generated',
    ticks: 3,
    lines: [],
  },
  {
    id: 'run-await-stack',
    name: 'await install stack',
    targetType: 'install_stack_versions',
    execution: 'user',
    runningDescription: 'Waiting for the install stack to be applied',
    description: 'Install stack applied',
    ticks: 4,
    lines: [],
  },
  systemStep(
    'run-install-state',
    'generate install state',
    'Install state generated'
  ),
  runnerHealthy('run-runner-healthy', 4),
  {
    id: 'run-sandbox-plan',
    name: 'reprovision sandbox plan',
    targetType: 'install_sandbox_runs',
    service: 'runner.sandbox.terraform',
    approval: 'terraform_plan',
    prompt: true,
    changes: { create: 2, update: 3, delete: 0, noop: 41 },
    policy: { warnings: ['S3 bucket should enable versioning'] },
    batch: BULK_BATCH,
    lines: job([
      info('executing job step planning'),
      info('Initializing the backend...'),
      info('Terraform has been successfully initialized!'),
      ...refresh('module.vpc', 'aws_subnet', 30),
      ...refresh('module.eks', 'aws_iam_role_policy_attachment', 50),
      warn('Deprecated attribute "acl" on aws_s3_bucket.assets'),
      info('Plan: 2 to add, 3 to change, 0 to destroy.'),
      info('step was completed successfully'),
    ]),
  },
  {
    id: 'run-sandbox-apply',
    name: 'reprovision sandbox apply plan',
    targetType: 'install_sandbox_runs',
    service: 'runner.sandbox.terraform',
    batch: BULK_BATCH,
    lines: job([
      info('executing job step applying'),
      ...Array.from({ length: 90 }, (_, index) =>
        info(
          `module.eks.aws_iam_role_policy_attachment.nodes[${index}]: Modifications complete after 1s`
        )
      ),
      info('aws_s3_bucket.assets: Creation complete after 2s'),
      info('Apply complete! Resources: 2 added, 3 changed, 0 destroyed.'),
      info('step was completed successfully'),
    ]),
  },
  {
    id: 'run-sync-secrets',
    name: 'sync secrets',
    targetType: 'install_workflow_steps',
    service: 'runner',
    lines: [
      info('syncing 3 secrets to the install cluster'),
      info('secret acme-api-env synced'),
      info('secret acme-db-credentials synced'),
      info('secret acme-worker-env synced'),
    ],
  },
  systemStep(
    'run-sandbox-dns',
    'reprovision sandbox dns if enabled',
    'Sandbox DNS is not enabled for this install'
  ),
  runnerHealthy('run-runner-healthy-2', 2),
  imageSync('img_acme_api', 6),
  imageSync('img_acme_web', 4),
  terraformPlan('acme_db', { create: 1, update: 3, delete: 0, noop: 58 }),
  terraformApply('acme_db'),
  actionRun('db_migrate', 'pre-deploy-component'),
  helmPlan('acme_api', { create: 0, update: 2, delete: 0, noop: 5 }, true, {
    warnings: [
      'Container image should not use the latest tag',
      'Deployment should define CPU limits',
    ],
    skipped: ['Pod security policy check was skipped'],
  }),
  helmApply('acme_api', undefined, 60),
  helmPlan('acme_worker', { create: 0, update: 1, delete: 0, noop: 4 }),
  helmApply(
    'acme_worker',
    {
      failAttempts: 2,
      failureDescription: 'Helm upgrade failed for acme_worker',
      failureLines: [
        warn('acme_worker: 0 of 3 replicas ready'),
        error('UPGRADE FAILED: context deadline exceeded'),
      ],
    },
    45
  ),
  manifestPlan('acme_ingress', { create: 1, update: 1, delete: 0, noop: 6 }),
  manifestApply('acme_ingress', {
    failAttempts: 3,
    awaitAction: true,
    failureDescription: 'Applying manifests failed for acme_ingress',
    failureLines: [
      error(
        'admission webhook "validate.nginx.ingress.kubernetes.io" denied the request'
      ),
    ],
  }),
  actionRun('smoke_test', 'post-deploy-component'),
]

const LARGE_COMPONENTS = Array.from(
  { length: 22 },
  (_, index) => `acme_svc_${String(index + 1).padStart(2, '0')}`
)

export const LARGE_RUN_SCRIPT: IScriptStep[] = [
  ...RUN_SCRIPT.slice(0, 5),
  ...LARGE_COMPONENTS.flatMap((name) => [
    helmPlan(name, { create: 0, update: 1, delete: 0, noop: 4 }),
    helmApply(name, undefined, 30),
  ]),
]
