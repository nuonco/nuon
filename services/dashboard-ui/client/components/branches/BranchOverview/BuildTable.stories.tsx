export default {
  title: 'Features / Branches / Branch overview / Build table',
}

import { BuildTable } from './BuildTable'
import {
  PreviewRunProgress,
  type TPreviewRunBuild,
} from '@/components/pull-requests/PreviewRunProgress'
import type { TChangedBuildRow } from './changed-builds'

const OverviewSections = BuildTable

const api: TChangedBuildRow = {
  id: 'api',
  name: 'api',
  status: 'success',
  changeReason: 'source_changed',
  kind: 'component',
}
const cache: TChangedBuildRow = {
  id: 'cache',
  name: 'cache',
  status: 'success',
  changeReason: 'config_changed',
  kind: 'component',
}
const sandbox: TChangedBuildRow = {
  id: 'sandbox',
  name: 'Sandbox',
  status: 'success',
  changeReason: 'source_changed',
  kind: 'sandbox',
}
const stack = (o: Partial<TChangedBuildRow> = {}): TChangedBuildRow => ({
  id: 'stack',
  name: 'Stack template',
  status: 'success',
  kind: 'stack',
  href: 'https://cdn.example.com/acme-app/stack-template.json',
  ...o,
})

export const OverviewBuilt = () => (
  <OverviewSections rows={[api, sandbox, stack(), cache]} />
)
export const OverviewReused = () => (
  <OverviewSections
    rows={[
      api,
      sandbox,
      stack({ status: 'skipped', changeReason: 'no_changes' }),
      cache,
    ]}
  />
)
export const OverviewNotShareable = () => (
  <OverviewSections
    rows={[
      api,
      sandbox,
      stack({
        status: 'skipped',
        href: undefined,
        skipReason:
          'The runner nested template declares a RunnerApiToken parameter.',
      }),
      cache,
    ]}
  />
)
export const OverviewStackFailed = () => (
  <OverviewSections
    rows={[api, sandbox, stack({ status: 'error', href: undefined }), cache]}
  />
)
export const OverviewStackInProgress = () => (
  <OverviewSections
    rows={[
      api,
      sandbox,
      stack({ status: 'in-progress', href: undefined }),
      cache,
    ]}
  />
)
export const OverviewNoSandbox = () => (
  <OverviewSections rows={[api, stack(), cache]} />
)
export const OverviewStackOnly = () => <OverviewSections rows={[stack()]} />

// Pull request preview: same sections, rows stay BuildRow expanders.
const previewRows: TPreviewRunBuild[] = [
  {
    component_id: 'cmp-api',
    component_name: 'api',
    component_type: 'external_image',
    status: 'success',
    change_reason: 'source_changed',
  },
  {
    component_id: 'cmp-worker',
    component_name: 'worker',
    component_type: 'helm_chart',
    status: 'building',
    change_reason: 'config_changed',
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
    download_url: 'https://cdn.example.com/acme-app/stack-template.json',
  },
]

const PreviewSections = ({ rows }: { rows: TPreviewRunBuild[] }) => (
  <PreviewRunProgress
    stages={[
      {
        id: 'build-components',
        label: 'Build components',
        status: 'in-progress',
      },
    ]}
    builds={rows}
  />
)

export const PreviewBuilding = () => <PreviewSections rows={previewRows} />
export const PreviewStackNotShareable = () => (
  <PreviewSections
    rows={previewRows.map((r) =>
      r.component_type === 'stack'
        ? {
            ...r,
            status: 'skipped',
            download_url: undefined,
            skip_reason:
              'The runner nested template declares a RunnerApiToken parameter.',
          }
        : r
    )}
  />
)
export const PreviewNoSandbox = () => (
  <PreviewSections
    rows={previewRows.filter((r) => r.component_type !== 'sandbox')}
  />
)
