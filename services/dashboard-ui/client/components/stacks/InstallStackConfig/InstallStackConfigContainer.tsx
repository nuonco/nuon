import { EditStackOverridesButton } from '@/components/installs/management/EditStackOverrides'
import { useInstall } from '@/hooks/use-install'
import { useInstallAppConfig } from '@/hooks/use-install-app-config'
import { InstallStackConfig } from './InstallStackConfig'

export const InstallStackConfigContainer = () => {
  const { install } = useInstall()
  const { appConfig: config, isLoading: isLoadingConfig } =
    useInstallAppConfig()

  const installConfig = install?.install_config

  const isRunnerOverridden = Boolean(
    installConfig?.runner_nested_template_url
  )
  const effectiveRunnerURL =
    installConfig?.runner_nested_template_url ||
    config?.stack?.runner_nested_template_url

  const isVpcOverridden = Boolean(installConfig?.vpc_nested_template_url)
  const effectiveVpcURL =
    installConfig?.vpc_nested_template_url ||
    config?.stack?.vpc_nested_template_url

  const appStacks = config?.stack?.custom_nested_stacks || []
  const installStacks = installConfig?.custom_nested_stacks || []
  const overrideMap = new Map(installStacks.map((s) => [s.name, s]))
  const seen = new Set<string>()
  const effectiveStacks = [
    ...appStacks.map((s) => {
      seen.add(s.name!)
      if (overrideMap.has(s.name!)) {
        return {
          ...overrideMap.get(s.name!)!,
          _status: 'overridden' as const,
        }
      }
      return { ...s, _status: 'default' as const }
    }),
    ...installStacks
      .filter((s) => !seen.has(s.name!))
      .map((s) => ({ ...s, _status: 'new' as const })),
  ]

  return (
    <InstallStackConfig
      actions={<EditStackOverridesButton variant="secondary" />}
      isLoading={isLoadingConfig}
      hasConfig={!!config}
      stackType={config?.stack?.type}
      stackName={config?.stack?.name}
      effectiveRunnerURL={effectiveRunnerURL}
      isRunnerOverridden={isRunnerOverridden}
      effectiveVpcURL={effectiveVpcURL}
      isVpcOverridden={isVpcOverridden}
      effectiveStacks={effectiveStacks}
    />
  )
}
