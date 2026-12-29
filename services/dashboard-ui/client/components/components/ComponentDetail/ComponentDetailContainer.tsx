import { useParams } from 'react-router'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { LabelBadge } from '@/components/common/LabelBadge'
import { BuildTimeline } from '@/components/builds/BuildTimeline'
import { ComponentDependencyGraphButton } from '@/components/components/ComponentDependencyGraph'
import { BuildComponentButton } from '@/components/components/management/BuildComponent'
import { HistoryPanelButton } from '@/components/layout/HistoryPanelButton'
import { useApp } from '@/hooks/use-app'
import { useOrg } from '@/hooks/use-org'
import {
  getAppConfig,
  getAppConfigs,
  getBranchWorkflowRuns,
  getComponent,
  getComponentBuild,
  getComponentBuilds,
} from '@/lib'
import { isTerminalStatusV2 } from '@/lib/sse/use-sse-resource-query'
import { ComponentDetail } from './ComponentDetail'

export const ComponentDetailContainer = () => {
  const { componentId, branchId } = useParams()
  const { org } = useOrg()
  const { app, labelColors } = useApp()

  const { data: component, isLoading: isLoadingComponent } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['component', org?.id, app?.id, componentId],
    queryFn: () => getComponent({ orgId: org.id, componentId: componentId! }),
    enabled: !!org?.id && !!app?.id && !!componentId,
  })

  const { data: branchRuns, isLoading: isLoadingBranchRuns } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['branch-runs-latest', org?.id, app?.id, branchId],
    queryFn: () =>
      getBranchWorkflowRuns({
        orgId: org.id,
        appId: app.id,
        branchId: branchId!,
        limit: 1,
      }),
    enabled: !!org?.id && !!app?.id && !!branchId,
  })
  const branchAppConfigId = branchId
    ? branchRuns?.data?.at(0)?.app_branch_runs?.at(0)?.app_config_id
    : undefined

  const { data: configs } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['app-configs', org?.id, app?.id],
    queryFn: () => getAppConfigs({ orgId: org.id, appId: app.id, limit: 1 }),
    enabled: !!org?.id && !!app?.id && !branchId,
  })

  const appConfigId = branchId ? branchAppConfigId : configs?.at(0)?.id

  const { data: appConfig, isLoading: isLoadingAppConfig } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['app-config', org?.id, app?.id, appConfigId, 'recurse'],
    queryFn: () =>
      getAppConfig({
        orgId: org.id,
        appId: app.id,
        appConfigId,
        recurse: true,
      }),
    enabled: !!org?.id && !!app?.id && !!appConfigId,
  })
  const isLoadingConfig =
    isLoadingAppConfig || (!!branchId && isLoadingBranchRuns)

  const config = appConfig?.component_config_connections?.find(
    (c) => c.component_id === componentId
  )

  const dependentIds =
    appConfig?.component_config_connections
      ?.filter((c) => c.component_dependency_ids?.includes(componentId!))
      .map((c) => c.component_id!)
      .filter(Boolean) ?? []

  const { data: latestBuilds } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['component-builds', org?.id, componentId, 0],
    queryFn: () =>
      getComponentBuilds({
        orgId: org.id,
        componentId: componentId!,
        limit: 10,
        offset: 0,
      }),
    enabled: !!org?.id && !!componentId,
  })
  const latestResolvedBuild = latestBuilds?.data?.find((b) => !!b.source_digest)

  const latestBuildSummary = latestBuilds?.data?.find(
    (b) => !branchId || b.app_branch_id === branchId
  )

  const { data: latestBuild } = useQuery({
    placeholderData: latestBuildSummary,
    queryKey: ['component-build', org?.id, componentId, latestBuildSummary?.id],
    queryFn: () =>
      getComponentBuild({
        orgId: org!.id,
        componentId: componentId!,
        buildId: latestBuildSummary!.id,
      }),
    enabled:
      !!org?.id && !!componentId && !!branchId && !!latestBuildSummary?.id,
    refetchInterval: (query) => {
      if (isTerminalStatusV2(query.state.data)) return false
      return 5000
    },
  })

  const appBase = branchId
    ? `/${org?.id}/apps/${app?.id}/branches/${branchId}`
    : `/${org?.id}/apps/${app?.id}`
  const componentBasePath = `${appBase}/components/${componentId}`
  const labelKeys = Object.keys(component?.labels ?? {}).sort()
  const history = (
    <BuildTimeline
      componentId={componentId!}
      componentName={component?.name ?? ''}
      shouldPoll
      branchId={branchId}
      excludeBuildId={latestBuild?.id}
    />
  )

  return (
    <ComponentDetail
      isLoadingComponent={isLoadingComponent}
      isLoadingConfig={isLoadingConfig}
      component={component}
      identity={
        labelKeys.length ? (
          <span className="flex flex-wrap gap-1">
            {labelKeys.map((k) => (
              <LabelBadge
                key={k}
                labelKey={k}
                labelValue={component?.labels?.[k]}
                size="sm"
                customColor={labelColors?.[k]}
              />
            ))}
          </span>
        ) : null
      }
      actions={
        <>
          <HistoryPanelButton title="Previous builds" history={history} />
          {component ? (
            <BuildComponentButton component={component} variant="primary" />
          ) : null}
        </>
      }
      latestBuild={latestBuild}
      config={config}
      latestResolvedBuild={
        latestResolvedBuild && org?.id
          ? { ...latestResolvedBuild, org_id: org.id }
          : null
      }
      currentBuild={
        branchId && latestBuild && org?.id
          ? {
              appId: app?.id,
              orgId: org.id,
              build: { ...latestBuild, org_id: org.id },
              buildHref: `${componentBasePath}/builds/${latestBuild.id}`,
            }
          : null
      }
      headerActions={
        appConfig && componentId && component?.name ? (
          <ComponentDependencyGraphButton
            componentId={componentId}
            componentName={component.name}
            componentType={component.type}
            appConfig={appConfig}
            basePath={`/${org?.id}/apps/${app?.id}/components`}
            size="sm"
          />
        ) : null
      }
      dependentIds={dependentIds}
    />
  )
}
