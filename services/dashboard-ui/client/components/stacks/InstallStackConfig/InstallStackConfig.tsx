import type { ReactNode } from 'react'
import { Badge } from '@/components/common/Badge'
import { Card } from '@/components/common/Card'
import { EmptyState } from '@/components/common/EmptyState'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { Skeleton } from '@/components/common/Skeleton'
import { Text } from '@/components/common/Text'
import { CustomStackTemplateURL } from '@/components/stacks/CustomStackTemplateURL'
import { PropertyGrid } from '@/components/common/PropertyGrid'
import { SectionHeader } from '@/components/layout/SectionHeader'
import type { TCustomNestedStack } from '@/types'

type TEffectiveStack = TCustomNestedStack & {
  _status: 'overridden' | 'default' | 'new'
}

export interface IInstallStackConfig {
  actions?: ReactNode
  isLoading?: boolean
  hasConfig?: boolean
  stackType?: string
  stackName?: string
  effectiveRunnerURL?: string
  isRunnerOverridden?: boolean
  effectiveVpcURL?: string
  isVpcOverridden?: boolean
  effectiveStacks?: TEffectiveStack[]
}

export const InstallStackConfig = ({
  actions,
  isLoading = false,
  hasConfig = false,
  stackType,
  stackName,
  effectiveRunnerURL,
  isRunnerOverridden = false,
  effectiveVpcURL,
  isVpcOverridden = false,
  effectiveStacks = [],
}: IInstallStackConfig) => {
  return (
    <>
      <SectionHeader
        title="Install stacks"
        description="View your install stack config and versions below."
        actions={actions}
      />

      {isLoading ? (
        <Card>
          <Skeleton width="135px" height="24px" />
          <div className="grid grid-cols-6 gap-3">
            <LabeledValue label={<Skeleton height="17px" width="60px" />}>
              <Skeleton height="17px" width="110px" />
            </LabeledValue>
            <LabeledValue label={<Skeleton height="17px" width="65px" />}>
              <Skeleton height="17px" width="180px" />
            </LabeledValue>
          </div>
        </Card>
      ) : !hasConfig ? (
        <Card>
          <EmptyState
            emptyTitle="No stack config"
            emptyMessage="Unable to load this install stack config"
            variant="table"
          />
        </Card>
      ) : (
        <Card>
          <Text weight="strong">Current stack config</Text>
          <div className="grid grid-cols-6 gap-3">
            <LabeledValue label="Stack type">{stackType}</LabeledValue>
            <LabeledValue label="Stack name">{stackName}</LabeledValue>
            {effectiveRunnerURL ? (
              <LabeledValue
                className="col-span-6"
                label={
                  <span className="flex items-center gap-2">
                    <Text variant="subtext" theme="neutral">
                      Runner nested template URL
                    </Text>
                    {isRunnerOverridden && (
                      <Badge size="sm" theme="info">
                        install override
                      </Badge>
                    )}
                  </span>
                }
              >
                <Link href={effectiveRunnerURL} isExternal>
                  {effectiveRunnerURL}
                </Link>
              </LabeledValue>
            ) : null}
            {effectiveVpcURL ? (
              <LabeledValue
                className="col-span-6"
                label={
                  <span className="flex items-center gap-2">
                    <Text variant="subtext" theme="neutral">
                      VPC nested template URL
                    </Text>
                    {isVpcOverridden && (
                      <Badge size="sm" theme="info">
                        install override
                      </Badge>
                    )}
                  </span>
                }
              >
                <Link href={effectiveVpcURL} isExternal>
                  {effectiveVpcURL}
                </Link>
              </LabeledValue>
            ) : null}
          </div>
          {effectiveStacks.length > 0 && (
            <div className="flex flex-col gap-2 mt-2">
              <Text variant="subtext" weight="strong">
                Custom nested stacks
              </Text>
              <PropertyGrid
                values={[...effectiveStacks].sort(
                  (a, b) => (a.index ?? 0) - (b.index ?? 0)
                )}
                columns={[
                  { key: 'index', header: 'Index' },
                  { key: 'name', header: 'Name' },
                  {
                    key: 'template_url',
                    header: 'Template URL',
                    render: (_value, stack) => (
                      <CustomStackTemplateURL stack={stack} />
                    ),
                  },
                  {
                    key: 'parameters',
                    header: 'Parameters',
                    render: (value) => (
                      <Text variant="subtext" family="mono">
                        {Object.keys(value ?? {}).length}
                      </Text>
                    ),
                  },
                  {
                    key: '_status',
                    header: 'Source',
                    render: (value) =>
                      value === 'overridden' ? (
                        <Badge size="sm" theme="info">
                          install override
                        </Badge>
                      ) : value === 'new' ? (
                        <Badge size="sm" theme="success">
                          install-only
                        </Badge>
                      ) : (
                        <Text variant="subtext" theme="neutral">
                          app config
                        </Text>
                      ),
                  },
                ]}
                gridTemplate="min-content 1fr 2fr min-content min-content"
                rowProps={(s) => ({ 'data-index': s.index })}
              />
            </div>
          )}
        </Card>
      )}

      <SectionHeader
        title="Stack versions"
        description="Each version this install has applied. Select a version to inspect its runs and outputs."
      />
    </>
  )
}
