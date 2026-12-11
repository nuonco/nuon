import { useSearchParams } from 'react-router'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useInstall } from '@/hooks/use-install'
import { useOrg } from '@/hooks/use-org'
import { getAppConfig, getLatestInstallRoles } from '@/lib'
import type { TInstallRolesConfigSource } from '@/lib/ctl-api/installs/get-latest-install-roles'
import type { TNamedIAMPolicy } from '@/lib/ctl-api/installs/get-install-app-permissions-config'
import { InstallRolesTable } from './InstallRolesTable'

const LIMIT = 10
const NO_NAMED_POLICIES: TNamedIAMPolicy[] = []

export const InstallRolesTableContainer = () => {
  const [searchParams] = useSearchParams()
  const { org } = useOrg()
  const { install } = useInstall()
  const offset = Number(searchParams.get('offset') ?? 0)
  const q = searchParams.get('q') || undefined
  const configSource: TInstallRolesConfigSource =
    searchParams.get('config_source') === 'applied_stack'
      ? 'applied_stack'
      : 'active'

  const { data: result, isLoading, isPlaceholderData } = useQuery({
    queryKey: [
      'install-roles-latest',
      org?.id,
      install?.id,
      offset,
      q,
      configSource,
    ],
    queryFn: () =>
      getLatestInstallRoles({
        installId: install.id,
        orgId: org.id,
        offset,
        limit: LIMIT,
        q,
        configSource: configSource === 'active' ? undefined : configSource,
      }),
    enabled: !!org?.id && !!install?.id,
    placeholderData: keepPreviousData,
  })

  const appConfigId =
    configSource === 'applied_stack'
      ? isPlaceholderData
        ? undefined
        : result?.data?.find((role) => role.app_role_config?.app_config_id)
            ?.app_role_config?.app_config_id
      : install?.app_config_id

  const { data: appConfig } = useQuery({
    queryKey: [
      'app-config',
      org?.id,
      install?.app_id,
      appConfigId,
      'roles-named-policies',
    ],
    queryFn: () =>
      getAppConfig({
        appId: install.app_id,
        appConfigId: appConfigId!,
        orgId: org.id,
        recurse: true,
      }),
    enabled: !!org?.id && !!install?.app_id && !!appConfigId,
  })

  const permissions = appConfig?.permissions as
    | { named_policies?: TNamedIAMPolicy[] }
    | undefined

  return (
    <InstallRolesTable
      roles={result?.data ?? []}
      namedPolicies={permissions?.named_policies ?? NO_NAMED_POLICIES}
      isLoading={isLoading}
      pagination={{
        hasNext: result?.pagination?.hasNext ?? false,
        offset,
        limit: LIMIT,
      }}
    />
  )
}
