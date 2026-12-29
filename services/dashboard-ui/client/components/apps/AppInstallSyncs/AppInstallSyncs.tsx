import type { ReactNode } from 'react'
import { Badge } from '@/components/common/Badge'
import { Card } from '@/components/common/Card'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Text } from '@/components/common/Text'
import { SectionHeader } from '@/components/layout/SectionHeader'

export interface IAppInstallSyncs {
  actions?: ReactNode
  timeline?: ReactNode
  installsConfig?: {
    source?: string
    repo?: string
    branch?: string
    directory?: string
  } | null
}

export const AppInstallSyncs = ({
  actions,
  timeline,
  installsConfig,
}: IAppInstallSyncs) => {
  return (
    <>
      <SectionHeader
        title="Install syncs"
        description="Sync install configurations from git."
        actions={actions}
      />

      {installsConfig ? (
        <Card>
          <Text weight="strong">Config source</Text>
          <div className="grid grid-cols-4 gap-3">
            <LabeledValue label="Source">
              <Badge variant="code" size="md">
                {installsConfig.source === 'config'
                  ? 'installs.toml'
                  : 'dashboard'}
              </Badge>
            </LabeledValue>
            <LabeledValue label="Repo">{installsConfig.repo}</LabeledValue>
            <LabeledValue label="Branch">{installsConfig.branch}</LabeledValue>
            {installsConfig.directory !== '.' ? (
              <LabeledValue label="Directory">
                /{installsConfig.directory}
              </LabeledValue>
            ) : null}
          </div>
        </Card>
      ) : null}

      <SectionHeader
        title="Sync history"
        description="Each run of the installs config sync. Select a run to see its results."
      />

      {timeline}
    </>
  )
}
