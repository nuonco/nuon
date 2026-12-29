import { HelmValuesFilesModal, HelmValuesModal } from '@/components/components/configs/HelmConfig'
import { KubernetesManifestModal } from '@/components/components/configs/KubernetesConfig'
import {
  TerraformVariablesFilesModal,
  TerraformVariablesModal,
} from '@/components/components/configs/TerraformConfig'
import {
  PulumiConfigModal,
  PulumiEnvVarsModal,
} from '@/components/components/configs/PulumiConfig'
import { useSurfaces } from '@/hooks/use-surfaces'
import type { TComponentConfig } from '@/types'

export const useComponentConfigButtons = (config?: TComponentConfig) => {
  const { addModal } = useSurfaces()
  const buttons: Array<{ label: string; onClick: () => void }> = []

  if (!config) return buttons

  switch (config.type) {
    case 'helm_chart':
      if (
        config.helm?.helm_config_json?.values &&
        Object.keys(config.helm.helm_config_json.values).length > 0
      ) {
        buttons.push({
          label: 'View values',
          onClick: () => {
            const modal = (
              <HelmValuesModal
                values={config.helm!.helm_config_json!.values!}
              />
            )
            addModal(modal)
          },
        })
      }
      if (
        config.helm?.helm_config_json?.values_files &&
        config.helm.helm_config_json.values_files.length > 0
      ) {
        buttons.push({
          label: 'View values files',
          onClick: () => {
            const modal = (
              <HelmValuesFilesModal
                valuesFiles={config.helm!.helm_config_json!.values_files!}
              />
            )
            addModal(modal)
          },
        })
      }
      break

    case 'terraform_module':
      if (
        config.terraform_module?.variables &&
        Object.keys(config.terraform_module.variables).length > 0
      ) {
        buttons.push({
          label: 'View variables',
          onClick: () => {
            const modal = (
              <TerraformVariablesModal
                variables={config.terraform_module!.variables!}
              />
            )
            addModal(modal)
          },
        })
      }
      if (
        config.terraform_module?.variables_files &&
        config.terraform_module.variables_files.length > 0
      ) {
        buttons.push({
          label: 'View variables files',
          onClick: () => {
            const modal = (
              <TerraformVariablesFilesModal
                variablesFiles={config.terraform_module!.variables_files!}
              />
            )
            addModal(modal)
          },
        })
      }
      break

    case 'kubernetes_manifest':
      if (config.kubernetes_manifest?.manifest) {
        buttons.push({
          label: 'View manifest',
          onClick: () => {
            const modal = (
              <KubernetesManifestModal
                manifest={config.kubernetes_manifest!.manifest!}
              />
            )
            addModal(modal)
          },
        })
      }
      break

    case 'pulumi':
      if (
        config.pulumi?.config &&
        Object.keys(config.pulumi.config).length > 0
      ) {
        buttons.push({
          label: 'View config',
          onClick: () => {
            const modal = <PulumiConfigModal config={config.pulumi!.config!} />
            addModal(modal)
          },
        })
      }
      if (
        config.pulumi?.env_vars &&
        Object.keys(config.pulumi.env_vars).length > 0
      ) {
        buttons.push({
          label: 'View env vars',
          onClick: () => {
            const modal = (
              <PulumiEnvVarsModal envVars={config.pulumi!.env_vars!} />
            )
            addModal(modal)
          },
        })
      }
      break
  }

  return buttons
}
