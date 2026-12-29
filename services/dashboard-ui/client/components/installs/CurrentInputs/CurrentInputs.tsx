import type { ReactNode } from 'react'
import { Banner } from '@/components/common/Banner'
import { Card } from '@/components/common/Card'
import { EmptyState } from '@/components/common/EmptyState'
import { Expand } from '@/components/common/Expand'
import { LabeledValue } from '@/components/common/LabeledValue'
import { PropertyGrid } from '@/components/common/PropertyGrid'
import { Skeleton } from '@/components/common/Skeleton'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { SectionHeader } from '@/components/layout/SectionHeader'
import { InputValue } from '@/components/installs/management/InputValue'
import {
  InputsFilterBar,
  InputsNoResults,
} from '@/components/installs/InputsFilter'
import { ComponentOverridesList } from '@/components/install-overrides/ComponentOverridesList'
import type {
  TAttributeFilter,
  TInputsFilterGroup,
  TSourceFilter,
} from '@/hooks/use-inputs-filter'
import type { TPhoneHomeAuthStatus } from '@/types'
import {
  COMPONENT_OVERRIDE_INPUT_GROUP,
  getInputDisplayName,
} from '@/utils/install-utils'

type TCloudPlatformMetadata = {
  target_account_id?: string
  observed_account_id?: string
  target_project_id?: string
  observed_project_id?: string
  target_subscription_id?: string
  observed_subscription_id?: string
  target_source?: string
}

const CLOUD_METADATA_LABELS: Array<{
  key: keyof TCloudPlatformMetadata
  label: string
}> = [
  { key: 'target_account_id', label: 'Target AWS account' },
  { key: 'observed_account_id', label: 'Observed AWS account' },
  { key: 'target_project_id', label: 'Target GCP project' },
  { key: 'observed_project_id', label: 'Observed GCP project' },
  { key: 'target_subscription_id', label: 'Target Azure subscription' },
  { key: 'observed_subscription_id', label: 'Observed Azure subscription' },
  { key: 'target_source', label: 'Target source' },
]

const PHONE_HOME_AUTH_LABELS: Array<{
  key: keyof TPhoneHomeAuthStatus
  label: string
}> = [
  { key: 'provisioned_at', label: 'Provisioned' },
  { key: 'last_verified_at', label: 'Last verified' },
  { key: 'last_rejected_at', label: 'Last rejected' },
]

export interface ICurrentInputs {
  actions?: ReactNode
  phoneHomeAuthEnabled?: boolean
  cloudMetadata?: TCloudPlatformMetadata
  phoneHomeAuth?: TPhoneHomeAuthStatus | null
  isLoading?: boolean
  hasConfig?: boolean
  hasInputs?: boolean
  redacted?: Record<string, string>
  search: string
  setSearch: (value: string) => void
  attributeFilters: TAttributeFilter[]
  sourceFilters: TSourceFilter[]
  setAttributeFilters: (value: TAttributeFilter[]) => void
  setSourceFilters: (value: TSourceFilter[]) => void
  toggleAttribute: (value: TAttributeFilter) => void
  toggleSource: (value: TSourceFilter) => void
  clearAllFilters: () => void
  clearAll: () => void
  filterCount: number
  hasActiveSearch: boolean
  hasActiveFilters: boolean
  filteredGroups: TInputsFilterGroup[]
  filteredFlatInputs: Array<[string, string]>
}

export const CurrentInputs = ({
  actions,
  phoneHomeAuthEnabled = false,
  cloudMetadata = {},
  phoneHomeAuth,
  isLoading = false,
  hasConfig = false,
  hasInputs = false,
  redacted = {},
  search,
  setSearch,
  attributeFilters,
  sourceFilters,
  setAttributeFilters,
  setSourceFilters,
  toggleAttribute,
  toggleSource,
  clearAllFilters,
  clearAll,
  filterCount,
  hasActiveSearch,
  hasActiveFilters,
  filteredGroups,
  filteredFlatInputs,
}: ICurrentInputs) => {
  const cloudMetadataRows = CLOUD_METADATA_LABELS.filter(
    ({ key }) => cloudMetadata[key]
  )
  const hasCloudIdentifier = cloudMetadataRows.some(
    ({ key }) => key !== 'target_source'
  )

  const noResultsEmpty = (
    <InputsNoResults
      search={search}
      hasActiveSearch={hasActiveSearch}
      hasActiveFilters={hasActiveFilters}
      onClearSearch={() => setSearch('')}
      onClearFilters={clearAllFilters}
      onClearAll={clearAll}
    />
  )

  return (
    <>
      {phoneHomeAuthEnabled && !hasCloudIdentifier && (
        <Banner theme="warn">
          <div className="flex flex-col">
            <Text weight="strong">No cloud platform metadata</Text>
            <Text variant="subtext" theme="neutral">
              Phone-home auth is enabled for this org, but this install has no
              target or observed cloud account recorded.
            </Text>
          </div>
        </Banner>
      )}

      <SectionHeader
        title="Current inputs"
        description="The current input values for this install."
        actions={actions}
      />

      {phoneHomeAuthEnabled && (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          {hasCloudIdentifier && (
            <Card className="flex flex-col gap-4 h-full">
              <Text weight="strong">Cloud Platform Metadata</Text>
              <div className="flex flex-wrap gap-6 items-start">
                {cloudMetadataRows.map(({ key, label }) => (
                  <LabeledValue key={key} label={label}>
                    <Text family="mono" variant="subtext">
                      {cloudMetadata[key]}
                    </Text>
                  </LabeledValue>
                ))}
              </div>
            </Card>
          )}
          <Card className="flex flex-col gap-4 h-full">
            <Text weight="strong">Phone Home Auth</Text>
            {phoneHomeAuth ? (
              <div className="flex flex-wrap gap-6 items-start">
                {PHONE_HOME_AUTH_LABELS.map(({ key, label }) => (
                  <LabeledValue key={key} label={label}>
                    {phoneHomeAuth[key] ? (
                      <Time
                        format="relative"
                        variant="subtext"
                        time={phoneHomeAuth[key]}
                      />
                    ) : (
                      <Text variant="subtext" theme="neutral">
                        —
                      </Text>
                    )}
                  </LabeledValue>
                ))}
              </div>
            ) : (
              <Text variant="subtext" theme="neutral">
                Phone-home credentials have not been provisioned for this
                install yet.
              </Text>
            )}
          </Card>
        </div>
      )}

      {!isLoading && (hasConfig || hasInputs) ? (
        <div className="flex justify-end">
          <InputsFilterBar
            search={search}
            onSearchChange={setSearch}
            showFilters={hasConfig}
            attributeFilters={attributeFilters}
            sourceFilters={sourceFilters}
            setAttributeFilters={setAttributeFilters}
            setSourceFilters={setSourceFilters}
            toggleAttribute={toggleAttribute}
            toggleSource={toggleSource}
            clearAllFilters={clearAllFilters}
            filterCount={filterCount}
            hasActiveFilters={hasActiveFilters}
          />
        </div>
      ) : null}

      {isLoading ? (
        <Skeleton height="200px" width="100%" />
      ) : hasConfig ? (
        filteredGroups.length === 0 ? (
          noResultsEmpty
        ) : (
          <div className="flex flex-col gap-4">
            {filteredGroups.map((group) => {
              const groupInputs = group.app_inputs ?? []
              if (groupInputs.length === 0) return null

              return (
                <Expand
                  isOpen
                  id={group.id}
                  key={group.id}
                  heading={
                    <div className="flex flex-col items-start">
                      <Text weight="strong">{group.display_name}</Text>
                      {group.description && (
                        <Text variant="subtext" theme="neutral">
                          {group.description}
                        </Text>
                      )}
                    </div>
                  }
                  className="border rounded-md"
                  headerClassName="!px-4"
                >
                  {group.name === COMPONENT_OVERRIDE_INPUT_GROUP ? (
                    <div className="p-4 border-t bg-black/[0.0075] dark:bg-white/[0.0075]">
                      <ComponentOverridesList
                        inputs={groupInputs}
                        values={redacted}
                      />
                    </div>
                  ) : (
                    <div className="p-4 border-t bg-black/[0.0075] dark:bg-white/[0.0075]">
                      <PropertyGrid
                        align="start"
                        columns={[
                          { key: 'name', header: 'Name' },
                          { key: 'value', header: 'Current value' },
                          { key: 'default', header: 'Default' },
                        ]}
                        gridTemplate="minmax(150px, 1fr) minmax(150px, 2fr) minmax(120px, 1fr)"
                        values={groupInputs.map((input) => ({
                          name: (
                            <span className="flex flex-col">
                              <Text variant="subtext" weight="strong">
                                {input.display_name}
                              </Text>
                              <Text
                                variant="label"
                                family="mono"
                                theme="neutral"
                              >
                                {input.name
                                  ? getInputDisplayName(input.name)
                                  : null}
                              </Text>
                            </span>
                          ),
                          value: (
                            <InputValue
                              name={input.name}
                              value={
                                input.name ? redacted[input.name] : undefined
                              }
                            />
                          ),
                          default: (
                            <Text variant="label" family="mono" theme="neutral">
                              {input?.default}
                            </Text>
                          ),
                        }))}
                      />
                    </div>
                  )}
                </Expand>
              )
            })}
          </div>
        )
      ) : hasInputs ? (
        filteredFlatInputs.length === 0 ? (
          noResultsEmpty
        ) : (
          <PropertyGrid
            values={filteredFlatInputs.map(([key, value]) => ({
              key: getInputDisplayName(key),
              value: <InputValue name={key} value={String(value)} />,
            }))}
          />
        )
      ) : (
        <EmptyState
          emptyTitle="No inputs configured"
          emptyMessage="This install doesn't have any inputs yet. Use the manage menu to edit inputs."
          variant="diagram"
          size="sm"
        />
      )}
    </>
  )
}
