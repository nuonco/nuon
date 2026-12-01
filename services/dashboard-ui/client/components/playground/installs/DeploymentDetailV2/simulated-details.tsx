import { ProcessCardComponent } from '@/components/runners/ProcessCard'
import { AwaitStackDetails } from '@/components/workflows/step-details/stack-details/AwaitStackDetails'
import { GenerateStackDetailsComponent } from '@/components/workflows/step-details/stack-details/GenerateStackDetails'
import type {
  TAppConfig,
  TInstallStack,
  TRunnerHealthCheck,
  TRunnerProcess,
  TWorkflowStep,
} from '@/types'

const minutesAgo = (minutes: number) =>
  new Date(Date.now() - minutes * 60_000).toISOString()

const appConfig = {
  stack: {
    name: 'acme-install-stack',
    description: 'Runner and network stack for acme installs',
    runner_nested_template_url: 'https://example.com/stacks/runner.yaml',
    vpc_nested_template_url: 'https://example.com/stacks/vpc.yaml',
    type: 'aws-cloudformation',
  },
} as TAppConfig

const stackOf = (applied: boolean) =>
  ({
    versions: [
      {
        id: 'ist-acme-2',
        composite_status: applied
          ? { status: 'active', status_human_description: 'Stack is running' }
          : {
              status: 'generating',
              status_human_description: 'Waiting for the stack to be applied',
            },
        runs: applied
          ? [
              {
                id: 'isr-acme-2',
                updated_at: minutesAgo(0),
                data_contents: {
                  vpc_id: 'vpc-0000000000acme',
                  region: 'us-east-1',
                },
              },
            ]
          : [],
      },
    ],
  }) as unknown as TInstallStack

const runnerProcess = {
  id: 'rpr-acme-1',
  type: 'install',
  composite_status: { status: 'active' },
  version: '0.19.0',
  labels: [],
  started_at: minutesAgo(90),
  warnings: [],
} as unknown as TRunnerProcess

const healthchecks = (healthy: boolean) =>
  Array.from({ length: 30 }, (_, index) => ({
    id: `hc-${index}`,
    status_code: healthy || index < 26 ? 0 : 900,
    minute_bucket: minutesAgo(30 - index),
  })) as TRunnerHealthCheck[]

export const renderSimulatedDetails = (step: TWorkflowStep) => {
  const done = step.status?.status === 'success'

  if (step.step_target_type === 'runners')
    return (
      <ProcessCardComponent
        process={runnerProcess}
        isConnected={done}
        heartbeatCreatedAt={minutesAgo(done ? 0 : 2)}
        configuredVersion="0.19.0"
        reportedVersion="0.19.0"
        healthchecks={healthchecks(done)}
      />
    )

  if (step.step_target_type === 'install_stack_versions')
    return step.name === 'generate install stack' ? (
      <GenerateStackDetailsComponent appConfig={appConfig} isLoading={!done} />
    ) : (
      <AwaitStackDetails stack={stackOf(done)} step={step} runnerType="aws" />
    )

  return null
}
