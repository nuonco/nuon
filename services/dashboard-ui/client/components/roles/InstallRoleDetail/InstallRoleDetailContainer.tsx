import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useNavigate, useSearchParams } from 'react-router'
import { useInstallLink } from '@/hooks/use-install-path'
import { useOrg } from '@/hooks/use-org'
import { useSurfaces } from '@/hooks/use-surfaces'
import { getInstallRoleUsages } from '@/lib'
import type { TInstallRole } from '@/lib/ctl-api/installs/get-latest-install-roles'
import type { TNamedIAMPolicy } from '@/lib/ctl-api/installs/get-install-app-permissions-config'
import {
  InstallRoleDetail,
  USAGE_LIMIT,
  USAGE_OFFSET_PARAM,
} from './InstallRoleDetail'

export const InstallRoleDetailContainer = ({
  installRole,
  namedPolicies = [],
}: {
  installRole: TInstallRole
  namedPolicies?: TNamedIAMPolicy[]
}) => {
  const installLink = useInstallLink()
  const { org } = useOrg()
  const { panels, removePanel } = useSurfaces()
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()

  const role = installRole.app_role_config
  const roleName = role?.name ?? ''
  const installId = installRole.install_id ?? ''
  const offset = Number(searchParams.get(USAGE_OFFSET_PARAM) ?? 0)

  const { data: result, isLoading: usagesLoading } = useQuery({
    queryKey: ['install-role-usages', org?.id, installId, roleName, offset],
    queryFn: () =>
      getInstallRoleUsages({
        installId,
        orgId: org.id,
        roleName,
        offset,
        limit: USAGE_LIMIT,
      }),
    enabled: !!org?.id && !!installId && !!roleName,
    placeholderData: keepPreviousData,
  })

  return (
    <InstallRoleDetail
      installRole={installRole}
      namedPolicies={namedPolicies}
      usages={result?.data}
      usagesLoading={usagesLoading}
      usagesHasNext={result?.pagination?.hasNext ?? false}
      usageOffset={offset}
      onViewWorkflow={(workflowId, stepId) => {
        const href = installLink({
          orgId: org?.id,
          installId,
          suffix: `/workflows/${workflowId}${stepId ? `?panel=${stepId}` : ''}`,
        })
        const topPanelId = panels?.at(-1)?.id
        if (topPanelId) removePanel(topPanelId)
        navigate(href)
      }}
    />
  )
}
