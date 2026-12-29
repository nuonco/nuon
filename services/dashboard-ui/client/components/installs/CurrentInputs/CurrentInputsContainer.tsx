import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { EditInputsButton } from '@/components/installs/management/EditInputs'
import {
  useInputsFilter,
  type TInputsFilterGroup,
} from '@/hooks/use-inputs-filter'
import { useInstall } from '@/hooks/use-install'
import { useInstallAppConfig } from '@/hooks/use-install-app-config'
import { useOrg } from '@/hooks/use-org'
import { getInstallCurrentInputs } from '@/lib'
import { normalizeAppInputGroups } from '@/utils/app-utils'
import { CurrentInputs } from './CurrentInputs'

type TCloudPlatformMetadata = {
  target_account_id?: string
  observed_account_id?: string
  target_project_id?: string
  observed_project_id?: string
  target_subscription_id?: string
  observed_subscription_id?: string
  target_source?: string
}

export const CurrentInputsContainer = () => {
  const { org } = useOrg()
  const { install } = useInstall()

  const phoneHomeAuthEnabled = !!org?.features?.['phone-home-auth']
  const cloudMetadata = (install?.cloud_platform_metadata ??
    {}) as TCloudPlatformMetadata
  const phoneHomeAuth = install?.phone_home_auth

  const { data: inputs, isLoading: inputsLoading } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['install-inputs', org?.id, install?.id],
    queryFn: () =>
      getInstallCurrentInputs({ orgId: org.id, installId: install.id }),
    enabled: !!org?.id && !!install?.id,
  })

  const { appConfig: config, isLoading: configLoading } = useInstallAppConfig()

  const isLoading = inputsLoading || configLoading
  const redacted = inputs?.redacted_values ?? {}
  const hasInputs = Object.keys(redacted).length > 0
  const inputGroups = config
    ? normalizeAppInputGroups(
        config.input?.input_groups ?? [],
        config.input?.inputs ?? []
      )
    : []
  const hasConfig = inputGroups.length > 0

  const filter = useInputsFilter({
    inputGroups: inputGroups as TInputsFilterGroup[],
    redacted,
  })

  return (
    <CurrentInputs
      actions={<EditInputsButton variant="secondary" />}
      phoneHomeAuthEnabled={phoneHomeAuthEnabled}
      cloudMetadata={cloudMetadata}
      phoneHomeAuth={phoneHomeAuth}
      isLoading={isLoading}
      hasConfig={hasConfig}
      hasInputs={hasInputs}
      redacted={redacted}
      {...filter}
    />
  )
}
