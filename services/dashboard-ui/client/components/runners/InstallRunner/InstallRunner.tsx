import type { ReactNode } from 'react'
import { Card } from '@/components/common/Card'
import { EmptyState } from '@/components/common/EmptyState'
import { ID } from '@/components/common/ID'
import { LabeledValue } from '@/components/common/LabeledValue'
import { DetailHeader } from '@/components/layout/DetailHeader'
import { SectionHeader } from '@/components/layout/SectionHeader'
import { ProcessCardComponent } from '@/components/runners/ProcessCard'
import type { TRunnerSettings } from '@/types'
import { humanize } from '@/utils/string-utils'

export type TInstallRunnerVariant = 'page' | 'embedded'

export interface IInstallRunner {
  actions?: ReactNode
  processes?: ReactNode
  processesLoading?: boolean
  recentJobs?: ReactNode
  runnerId?: string
  settings?: TRunnerSettings
  settingsLoading?: boolean
  statusBanner?: ReactNode
  variant?: TInstallRunnerVariant
}

const configuredValue = (value?: string) => value || '-'

const RunnerConfiguration = ({
  settings,
  loading,
}: {
  settings?: TRunnerSettings
  loading?: boolean
}) => {
  if (!loading && !settings) return null

  return (
    <>
      <SectionHeader title="Configuration" />
      <Card>
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-x-6 gap-y-4">
          <LabeledValue label="Instance version" loading={loading}>
            {configuredValue(settings?.container_image_tag)}
          </LabeledValue>
          <LabeledValue label="Management version" loading={loading}>
            {configuredValue(settings?.binary_version)}
          </LabeledValue>
          <LabeledValue label="Auth method" loading={loading}>
            {settings?.aws_auth_method
              ? humanize(settings.aws_auth_method)
              : '-'}
          </LabeledValue>
        </div>
      </Card>
    </>
  )
}

export const InstallRunner = ({
  actions,
  processes,
  processesLoading,
  recentJobs,
  runnerId,
  settings,
  settingsLoading,
  statusBanner,
  variant = 'page',
}: IInstallRunner) => {
  const isEmbedded = variant === 'embedded'

  return (
    <div className="flex flex-col gap-4 md:gap-6">
      {isEmbedded ? (
        <div className="flex flex-row flex-wrap items-center justify-between gap-4">
          <span className="min-w-0">
            <ID>{runnerId}</ID>
          </span>
          {actions}
        </div>
      ) : (
        <DetailHeader
          backLink={false}
          title="Install runner"
          id={runnerId}
          actions={actions}
        />
      )}

      {statusBanner}

      <RunnerConfiguration settings={settings} loading={settingsLoading} />

      {isEmbedded ? null : <SectionHeader title="Processes" />}

      {processesLoading ? (
        <div className="@container">
          <div className="grid grid-cols-1 @5xl:grid-cols-2 gap-6 items-start">
            <ProcessCardComponent loading />
            <ProcessCardComponent loading />
          </div>
        </div>
      ) : processes ? (
        processes
      ) : (
        <Card>
          <EmptyState
            emptyTitle="No active processes"
            emptyMessage="No runner processes are currently active or offline."
            variant="table"
          />
        </Card>
      )}

      {recentJobs ? (
        <>
          <SectionHeader title="Recent jobs" />
          {recentJobs}
        </>
      ) : null}
    </div>
  )
}

export const InstallRunnerMissing = () => (
  <EmptyState
    emptyTitle="No runner"
    emptyMessage="This install does not have a runner yet."
    variant="diagram"
  />
)
