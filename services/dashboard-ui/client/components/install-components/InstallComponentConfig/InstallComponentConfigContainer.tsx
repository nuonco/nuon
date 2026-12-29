import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useInstallAppConfig } from '@/hooks/use-install-app-config'
import { useInstallPage } from '@/hooks/use-install-path'
import { useOrg } from '@/hooks/use-org'
import { getInstallComponent, getInstallComponentBuilds } from '@/lib'
import { groupComponentOverrideInputs } from '@/utils/install-utils'
import { InstallComponentConfig } from './InstallComponentConfig'

export const InstallComponentConfigContainer = ({
  componentId,
}: {
  componentId: string
}) => {
  const { org } = useOrg()
  const { install } = useInstallPage()
  const { appConfig, isLoading: isLoadingConfig } = useInstallAppConfig()

  const { data: installComponent } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['install-component', org?.id, install?.id, componentId],
    queryFn: () =>
      getInstallComponent({
        orgId: org.id,
        installId: install.id,
        componentId,
      }),
    enabled: !!org?.id && !!install?.id && !!componentId,
  })

  const { data: latestBuilds } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: [
      'install-component-builds',
      org?.id,
      install?.id,
      componentId,
      0,
    ],
    queryFn: () =>
      getInstallComponentBuilds({
        orgId: org.id,
        installId: install.id,
        componentId,
        limit: 10,
        offset: 0,
      }),
    enabled: !!org?.id && !!install?.id && !!componentId,
  })

  const component = installComponent?.component
  const config = appConfig?.component_config_connections?.find(
    (connection) => connection.component_id === componentId
  )
  const dependentIds =
    appConfig?.component_config_connections
      ?.filter((connection) =>
        connection.component_dependency_ids?.includes(componentId)
      )
      .map((connection) => connection.component_id!)
      .filter(Boolean) ?? []
  const overrideCard = groupComponentOverrideInputs(
    appConfig?.input?.inputs ?? []
  ).find((card) => card.component === component?.name)

  return (
    <InstallComponentConfig
      appConfig={appConfig}
      componentId={componentId}
      config={config}
      dependentIds={dependentIds}
      installComponent={installComponent}
      installValues={install?.install_inputs?.at(0)?.values}
      isLoadingConfig={isLoadingConfig}
      latestBuilds={latestBuilds?.data}
      latestDeploy={installComponent?.install_deploys?.[0]}
      overrideCard={overrideCard}
    />
  )
}
