export default {
  title: 'Features / Workflows / Stack details / App stack template source',
}

import {
  AppStackTemplateSource,
  PerInstallStackTemplateFallback,
} from './AppStackTemplateSource'

const mockAWSParameterValues = {
  InstallID: 'inl4xabsyaqxp0cb2oy5l8urvf',
  OrgID: 'orgnwi4odoca7y0z9wddc1767e',
  AppID: 'appc5jr0n8v1a1xwm0s3z2kf0',
  RunnerID: 'run4dbg9i5fzwdlq7zk1llbout',
  PhoneHomeID: 'ph38no0qz8sxsbqa13dgs2pfb3',
  PhoneHomeURL:
    'https://api.nuon.co/v1/installs/inl4xabsyaqxp0cb2oy5l8urvf/phone-home/aws3no0qz8sxsbqa13dgs2pfb3',
  PhoneHomeSecretARN:
    'arn:aws:secretsmanager:us-east-1:123456789012:secret:nuon/inl4xabsyaqxp0cb2oy5l8urvf/phone-home',
  region: 'us-east-1',
  InstallInputClusterName: 'acme-prod',
  AWSNestedStackParametersVpcCidr: '10.20.0.0/16',
}

const mockAzureParameterValues = {
  InstallID: 'inlazure8cb2oy5l8urvfabsy',
  OrgID: 'orgnwi4odoca7y0z9wddc1767e',
  AppID: 'appc5jr0n8v1a1xwm0s3z2kf0',
  RunnerID: 'runazuredbg9i5fzwdlq7zk1l',
  PhoneHomeID: 'phazure0qz8sxsbqa13dgs2pf',
  PhoneHomeURL:
    'https://api.nuon.co/v1/installs/inlazure8cb2oy5l8urvfabsy/phone-home/azurenoqz8sxsbqa13dgs2pf',
  PhoneHomeSecretARN:
    'https://acme-vault.vault.azure.net/secrets/nuon-inlazure8cb2oy5l8urvfabsy-phone-home',
  region: 'eastus',
  InstallInputClusterName: 'acme-staging',
}

export const AWSShared = () => (
  <div className="max-w-2xl p-4">
    <AppStackTemplateSource
      platform="aws"
      templateUrl="https://cdn.nuon.co/templates/acme-app/appc5jr0n8v1a1xwm0s3z2kf0/stack-template.json"
      parameterValues={mockAWSParameterValues}
    />
  </div>
)

export const AzureShared = () => (
  <div className="max-w-2xl p-4">
    <AppStackTemplateSource
      platform="azure"
      templateUrl="https://storage.azure.com/templates/acme-app/appc5jr0n8v1a1xwm0s3z2kf0/stack-template.json"
      parameterValues={mockAzureParameterValues}
      parametersFileUrl="https://storage.azure.com/templates/acme-app/appc5jr0n8v1a1xwm0s3z2kf0/inlazure8cb2oy5l8urvfabsy-parameters.json"
    />
  </div>
)

export const Loading = () => (
  <div className="max-w-2xl p-4">
    <AppStackTemplateSource platform="aws" loading />
  </div>
)

export const PerInstallFallbackVPCNestedTemplate = () => (
  <div className="max-w-2xl p-4">
    <PerInstallStackTemplateFallback fallbackReason="This install overrides VPCNestedTemplateURL, so it uses its own per-install template instead of the app version's shared template." />
  </div>
)

export const PerInstallFallbackRunnerNestedTemplate = () => (
  <div className="max-w-2xl p-4">
    <PerInstallStackTemplateFallback fallbackReason="This install overrides RunnerNestedTemplateURL, so it uses its own per-install template instead of the app version's shared template." />
  </div>
)

export const PerInstallFallbackCustomNestedStacks = () => (
  <div className="max-w-2xl p-4">
    <PerInstallStackTemplateFallback fallbackReason="This install overrides CustomNestedStacks, so it uses its own per-install template instead of the app version's shared template." />
  </div>
)
