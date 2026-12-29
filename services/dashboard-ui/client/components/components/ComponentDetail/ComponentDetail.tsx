import type { ReactNode } from 'react'
import { Badge } from '@/components/common/Badge'
import { EmptyState } from '@/components/common/EmptyState/EmptyState'
import { StatusWithDescription } from '@/components/common/StatusWithDescription'
import { Text } from '@/components/common/Text'
import { CurrentComponentBuild } from '@/components/builds/CurrentComponentBuild'
import { ComponentConfigCard } from '@/components/components/ComponentConfigCard'
import { ComponentDependencies } from '@/components/components/ComponentDependencies'
import { ComponentType } from '@/components/components/ComponentType'
import { DetailHeader } from '@/components/layout/DetailHeader'
import { DetailPage } from '@/components/layout/DetailPage'
import type {
  TBuild,
  TComponent,
  TComponentBuild,
  TComponentConfig,
} from '@/types'

export interface IComponentDetail {
  isLoadingComponent?: boolean
  isLoadingConfig?: boolean
  component?: TComponent | null
  identity?: ReactNode
  actions?: ReactNode
  latestBuild?: TComponentBuild | null
  config?: TComponentConfig | null
  latestResolvedBuild?: TBuild | null
  currentBuild?: {
    appId?: string
    orgId?: string
    build: TBuild
    buildHref: string
  } | null
  headerActions?: ReactNode
  dependentIds?: string[]
}

export const ComponentDetail = ({
  isLoadingComponent = false,
  isLoadingConfig = false,
  component,
  identity,
  actions,
  latestBuild,
  config,
  latestResolvedBuild,
  currentBuild,
  headerActions,
  dependentIds = [],
}: IComponentDetail) => {
  return (
    <DetailPage
      header={
        <DetailHeader
          icon={
            <ComponentType
              type={component?.type}
              displayVariant="icon-only"
              colorVariant="color"
              iconSize="24"
            />
          }
          title={component?.name}
          loading={isLoadingComponent}
          loadingWidth={20}
          status={
            latestBuild || config?.toggleable ? (
              <>
                {latestBuild ? (
                  <StatusWithDescription
                    statusProps={{
                      status:
                        latestBuild.status_v2?.status ?? latestBuild.status,
                    }}
                    tooltipProps={{
                      tipContent:
                        latestBuild.status_v2?.status_human_description ??
                        latestBuild.status_description,
                    }}
                  />
                ) : null}
                {config?.toggleable ? (
                  <>
                    <Badge size="sm" theme="info">
                      Toggleable
                    </Badge>
                    <Badge
                      size="sm"
                      theme={config?.default_enabled ? 'success' : 'neutral'}
                    >
                      {config?.default_enabled
                        ? 'Default: on'
                        : 'Default: off'}
                    </Badge>
                  </>
                ) : null}
              </>
            ) : null
          }
          identity={identity}
          actions={actions}
        />
      }
    >
      {isLoadingConfig ? (
        <ComponentConfigCard loading />
      ) : config ? (
        <div className="flex flex-col gap-4">
          {currentBuild ? (
            <CurrentComponentBuild
              appId={currentBuild.appId}
              orgId={currentBuild.orgId}
              build={currentBuild.build}
              buildHref={currentBuild.buildHref}
            />
          ) : null}
          <ComponentConfigCard
            config={config}
            latestBuild={latestResolvedBuild}
            headerActions={headerActions}
            footer={
              config.component_dependency_ids?.length ||
              dependentIds.length > 0 ? (
                <>
                  {config.component_dependency_ids?.length ? (
                    <div className="flex flex-col gap-2">
                      <Text variant="body" weight="strong" level={5}>
                        Dependencies
                      </Text>
                      <ComponentDependencies
                        deps={config.component_dependency_ids}
                        variant="inline"
                      />
                    </div>
                  ) : null}
                  {dependentIds.length > 0 ? (
                    <div className="flex flex-col gap-2">
                      <Text variant="body" weight="strong" level={5}>
                        Dependents
                      </Text>
                      <ComponentDependencies
                        deps={dependentIds}
                        variant="inline"
                        tooltipTitle="More dependents"
                      />
                    </div>
                  ) : null}
                </>
              ) : undefined
            }
          />
        </div>
      ) : (
        <EmptyState
          variant="table"
          emptyTitle="No configuration"
          emptyMessage="This component has no configuration yet."
        />
      )}
    </DetailPage>
  )
}
