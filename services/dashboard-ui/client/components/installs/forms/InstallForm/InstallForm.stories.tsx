import { ModalStory } from '@/components/__stories__/helpers'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import type { TAppCloudConnection, TAppInputConfig } from '@/types'
import { InstallForm } from './InstallForm'
import { StackOnlyCheckbox } from './StackOnlyCheckbox'
import { useInstallForm } from './useInstallForm'
import type { InstallPlatform } from './schema'

export default { title: 'Features / Installs / Forms / Install form' }

const inputConfig = {
  id: 'cfg-1',
  input_groups: [
    {
      id: 'g1',
      display_name: 'Application settings',
      description: 'Configure the application for this install.',
      index: 0,
      app_inputs: [
        {
          id: 'i1',
          name: 'database_url',
          display_name: 'Database URL',
          description: 'Connection string for the primary database.',
          type: 'string',
          required: true,
          source: 'vendor',
          index: 0,
        },
        {
          id: 'i2',
          name: 'enable_backups',
          display_name: 'Enable backups',
          type: 'bool',
          default: 'true',
          source: 'vendor',
          index: 1,
        },
        {
          id: 'i3',
          name: 'extra_config',
          display_name: 'Extra config',
          description: 'Optional YAML overrides.',
          type: 'yaml',
          required: false,
          source: 'vendor',
          index: 2,
        },
      ],
    },
  ],
} as unknown as TAppInputConfig

const awsConnections: TAppCloudConnection[] = [
  {
    id: 'cc-1',
    name: 'acme-prod',
    platform: 'aws',
    preset: 'stacks',
    status: 'verified',
    target_id: '123456789012',
  },
]

const CreateStory = ({
  platform,
  withInputs,
  cloudConnections,
  cloudConnectionsError,
}: {
  platform: InstallPlatform
  withInputs?: boolean
  cloudConnections?: TAppCloudConnection[]
  cloudConnectionsError?: string
}) => {
  const { form } = useInstallForm({
    mode: 'create',
    platform,
    inputConfig: withInputs ? inputConfig : undefined,
    onSubmit: () => {},
  })

  return (
    <div className="p-6 flex flex-col gap-6">
      <InstallForm
        form={form}
        mode="create"
        platform={platform}
        inputConfig={withInputs ? inputConfig : undefined}
        cloudConnections={cloudConnections}
        cloudConnectionsError={cloudConnectionsError}
      />
      <StackOnlyCheckbox form={form} />
    </div>
  )
}

export const CreateAws = () => <CreateStory platform="aws" />
export const CreateAwsWithInputs = () => (
  <CreateStory platform="aws" withInputs />
)
export const CreateAwsWithConnections = () => (
  <CreateStory platform="aws" cloudConnections={awsConnections} />
)
export const CreateAwsConnectionsUnavailable = () => (
  <CreateStory
    platform="aws"
    cloudConnections={[]}
    cloudConnectionsError="AWS connections could not be loaded. You can still create the install without one."
  />
)
export const CreateAzure = () => <CreateStory platform="azure" />
export const CreateGcp = () => <CreateStory platform="gcp" />

const CreateModalHarness = (props: IModal) => {
  const { form, canSubmit } = useInstallForm({
    mode: 'create',
    platform: 'gcp',
    onSubmit: () => {},
  })

  return (
    <Modal
      heading="Create install"
      primaryActionTrigger={{
        children: 'Create install',
        disabled: !canSubmit,
        onClick: () => form.handleSubmit(),
        variant: 'primary',
      }}
      footerActions={<StackOnlyCheckbox form={form} />}
      {...props}
    >
      <InstallForm form={form} mode="create" platform="gcp" />
    </Modal>
  )
}

export const CreateModal = () => (
  <ModalStory>
    <CreateModalHarness />
  </ModalStory>
)
