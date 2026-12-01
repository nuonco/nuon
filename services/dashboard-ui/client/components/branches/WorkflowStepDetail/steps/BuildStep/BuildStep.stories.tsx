export default {
  title: 'Features / Branches / Workflow step detail / Build step',
}

import type { ReactNode } from 'react'
import { BuildRow, BuildRowDetail, BuildStep } from './BuildStep'
import { AppContext } from '@/providers/app-provider'
import type { TCompositeError } from '@/types'

const RowList = ({ children }: { children: ReactNode }) => (
  <div className="border rounded-[10px] divide-y overflow-hidden">
    {children}
  </div>
)

const mockApp = { id: 'app-1', name: 'demo-app' } as any

const buildError: TCompositeError = {
  type: 'build.source_fetch_failed',
  severity: 'error',
  message: 'Unable to fetch the build source',
  sections: [
    {
      heading: 'How to fix',
      body: 'Check that the repository and ref exist, then retry the build.',
    },
  ],
}

const WithApp = ({ children }: { children: ReactNode }) => (
  <AppContext.Provider
    value={{ app: mockApp, labelColors: {}, refresh: () => {} }}
  >
    {children}
  </AppContext.Provider>
)

export const Rows = () => (
  <RowList>
    <BuildRow
      rowId="c1"
      type="terraform_module"
      build={{
        component_id: 'c1',
        component_name: 'rds_subnet',
        status: 'success',
        change_reason: 'source_changed',
      }}
    />
    <BuildRow
      rowId="c2"
      type="helm_chart"
      build={{
        component_id: 'c2',
        component_name: 'coder',
        status: 'skipped',
        change_reason: 'no_changes',
      }}
    />
    <BuildRow
      rowId="c3"
      type="external_image"
      build={{
        component_id: 'c3',
        component_name: 'api',
        status: 'in-progress',
        change_reason: 'config_changed',
      }}
    />
    <BuildRow
      rowId="c4"
      type="kubernetes_manifest"
      build={{
        component_id: 'c4',
        component_name: 'migrations',
        status: 'error',
        change_reason: 'source_changed',
      }}
    />
    <BuildRow
      rowId="sandbox"
      build={{
        component_id: 'sandbox',
        component_type: 'sandbox',
        component_name: 'Sandbox',
        status: 'skipped',
        change_reason: 'no_changes',
      }}
    />
  </RowList>
)

export const Deployed = () => (
  <RowList>
    <BuildRow
      rowId="c1"
      type="terraform_module"
      build={{
        component_id: 'c1',
        component_name: 'rds_subnet',
        status: 'success',
        cache_status: 'partial cache',
      }}
    />
  </RowList>
)

export const InProgress = () => (
  <RowList>
    <BuildRow
      rowId="c1"
      type="external_image"
      build={{
        component_id: 'c1',
        component_name: 'api',
        status: 'in-progress',
        cache_status: 'no cache',
      }}
    />
  </RowList>
)

export const NoType = () => (
  <RowList>
    <BuildRow
      rowId="c1"
      build={{
        component_id: 'c1',
        component_name: 'unknown-component',
        status: 'success',
      }}
    />
  </RowList>
)

export const StartingBuilds = () => (
  <WithApp>
    <BuildStep metadata={{ builds: [] }} status="in-progress" />
  </WithApp>
)

export const WaitingToStartBuilds = () => (
  <WithApp>
    <BuildStep metadata={{ builds: [] }} status="pending" />
  </WithApp>
)

export const ComponentBuildError = () => (
  <BuildRowDetail
    detail={{
      id: 'build-1',
      org_id: 'org-1',
      status: 'error',
      created_at: '2026-08-11T10:00:00Z',
      updated_at: '2026-08-11T10:01:00Z',
      composite_error: buildError,
    }}
    buildHref="/org-1/apps/app-1/components/c1/builds/build-1"
  />
)

export const SandboxBuildError = () => (
  <BuildRowDetail
    detail={{
      id: 'sandbox-build-1',
      status: 'error',
      created_at: '2026-08-11T10:00:00Z',
      updated_at: '2026-08-11T10:01:00Z',
      composite_error: buildError,
    }}
    buildHref="/org-1/apps/app-1/sandbox/builds/sandbox-build-1"
  />
)

export const LoadingBuildDetails = () => <BuildRowDetail isLoading />

export const MissingBuildDetails = () => <BuildRowDetail />

// Stack template row — one story per state, named after the row's status in
// the "Package app version" step. Platform defaults to AWS; see the platform
// variants below for Azure and GCP.
export const StackTemplateBuilt = () => (
  <RowList>
    <BuildRow
      rowId="stack"
      build={{
        component_id: 'stack',
        component_type: 'stack',
        component_name: 'Stack template',
        status: 'success',
        change_reason: 'source_changed',
        platform: 'aws',
        download_url:
          'https://cdn.nuon.co/templates/acme-app/appc5jr0n8v1a1xwm0s3z2kf0/stack-template.json',
      }}
    />
  </RowList>
)

export const StackTemplateReused = () => (
  <RowList>
    <BuildRow
      rowId="stack"
      build={{
        component_id: 'stack',
        component_type: 'stack',
        component_name: 'Stack template',
        status: 'skipped',
        change_reason: 'no_changes',
        platform: 'aws',
        download_url:
          'https://cdn.nuon.co/templates/acme-app/appc5jr0n8v1a1xwm0s3z2kf0/stack-template.json',
      }}
    />
  </RowList>
)

export const StackTemplateSkippedRunnerToken = () => (
  <RowList>
    <BuildRow
      rowId="stack"
      build={{
        component_id: 'stack',
        component_type: 'stack',
        component_name: 'Stack template',
        status: 'skipped',
        platform: 'aws',
        skip_reason:
          'The runner nested template declares a RunnerApiToken parameter. Upgrade the runner nested template to v0.4.0 or newer to get a shared stack template.',
      }}
    />
  </RowList>
)

export const StackTemplateSkippedPhoneHome = () => (
  <RowList>
    <BuildRow
      rowId="stack"
      build={{
        component_id: 'stack',
        component_type: 'stack',
        component_name: 'Stack template',
        status: 'skipped',
        platform: 'azure',
        skip_reason:
          'Phone-home auth is not active for this platform, so the runner has no way to fetch its token from a shared template.',
      }}
    />
  </RowList>
)

export const StackTemplateSkippedUnparametrizedField = () => (
  <RowList>
    <BuildRow
      rowId="stack"
      build={{
        component_id: 'stack',
        component_type: 'stack',
        component_name: 'Stack template',
        status: 'skipped',
        platform: 'aws',
        skip_reason:
          'The IAM policy field "resource_arn_prefix" references install state that cannot be expressed as a template parameter.',
      }}
    />
  </RowList>
)

export const StackTemplateFailed = () => (
  <RowList>
    <BuildRow
      rowId="stack"
      build={{
        component_id: 'stack',
        component_type: 'stack',
        component_name: 'Stack template',
        status: 'error',
        platform: 'aws',
        error_message: 'Rendering the AWS nested stack parameters failed.',
      }}
    />
  </RowList>
)

export const StackTemplateInProgress = () => (
  <RowList>
    <BuildRow
      rowId="stack"
      build={{
        component_id: 'stack',
        component_type: 'stack',
        component_name: 'Stack template',
        status: 'in-progress',
        platform: 'aws',
      }}
    />
  </RowList>
)

// Platform variants — the row differs by platform only in its template label
// and, for GCP, that it produces tfvars rather than a CloudFormation/ARM
// template.
export const StackTemplateAWS = () => (
  <RowList>
    <BuildRow
      rowId="stack"
      build={{
        component_id: 'stack',
        component_type: 'stack',
        component_name: 'Stack template',
        status: 'success',
        change_reason: 'source_changed',
        platform: 'aws',
        download_url:
          'https://cdn.nuon.co/templates/acme-app/appc5jr0n8v1a1xwm0s3z2kf0/stack-template.json',
      }}
    />
  </RowList>
)

export const StackTemplateAzure = () => (
  <RowList>
    <BuildRow
      rowId="stack"
      build={{
        component_id: 'stack',
        component_type: 'stack',
        component_name: 'Stack template',
        status: 'success',
        change_reason: 'source_changed',
        platform: 'azure',
        download_url:
          'https://cdn.nuon.co/templates/acme-app/appc5jr0n8v1a1xwm0s3z2kf0/stack-template.json',
      }}
    />
  </RowList>
)

export const StackTemplateGCP = () => (
  <RowList>
    <BuildRow
      rowId="stack"
      build={{
        component_id: 'stack',
        component_type: 'stack',
        component_name: 'Stack template',
        status: 'success',
        change_reason: 'source_changed',
        platform: 'gcp',
        download_url:
          'https://cdn.nuon.co/templates/acme-app/appc5jr0n8v1a1xwm0s3z2kf0/stack.tfvars',
      }}
    />
  </RowList>
)

// A full "Package app version" step: components, sandbox and the stack
// template row together, as the step renders them.
export const PackageAppVersion = () => (
  <WithApp>
    <BuildStep
      status="success"
      metadata={{
        builds: [
          {
            component_id: 'c1',
            component_name: 'rds_subnet',
            component_type: 'terraform_module',
            status: 'success',
            change_reason: 'source_changed',
          },
          {
            component_id: 'c2',
            component_name: 'api',
            component_type: 'external_image',
            status: 'success',
            change_reason: 'no_changes',
          },
          {
            component_id: 'sandbox',
            component_type: 'sandbox',
            component_name: 'Sandbox',
            status: 'success',
            change_reason: 'source_changed',
          },
          {
            component_id: 'stack',
            component_type: 'stack',
            component_name: 'Stack template',
            status: 'success',
            change_reason: 'source_changed',
            platform: 'aws',
            download_url:
              'https://cdn.nuon.co/templates/acme-app/appc5jr0n8v1a1xwm0s3z2kf0/stack-template.json',
          },
        ],
      }}
    />
  </WithApp>
)

export const PackageAppVersionStackNotShareable = () => (
  <WithApp>
    <BuildStep
      status="success"
      metadata={{
        builds: [
          {
            component_id: 'c1',
            component_name: 'rds_subnet',
            component_type: 'terraform_module',
            status: 'success',
            change_reason: 'no_changes',
          },
          {
            component_id: 'sandbox',
            component_type: 'sandbox',
            component_name: 'Sandbox',
            status: 'success',
            change_reason: 'no_changes',
          },
          {
            component_id: 'stack',
            component_type: 'stack',
            component_name: 'Stack template',
            status: 'skipped',
            platform: 'aws',
            skip_reason:
              'The runner nested template declares a RunnerApiToken parameter. Upgrade the runner nested template to v0.4.0 or newer to get a shared stack template.',
          },
        ],
      }}
    />
  </WithApp>
)
