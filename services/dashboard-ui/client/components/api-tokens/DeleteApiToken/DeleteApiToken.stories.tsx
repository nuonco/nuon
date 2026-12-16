export default {
  title: 'Features / API tokens / Delete API token',
}

import { ModalStory } from '@/components/__stories__/helpers'
import { DeleteApiTokenModal } from './DeleteApiToken'

const noop = () => {}

export const Default = () => (
  <ModalStory>
    <DeleteApiTokenModal
      tokenName="ci-deploy"
      tokenId="tok0acmeci0000000000000000"
      isPending={false}
      error={null}
      onSubmit={noop}
    />
  </ModalStory>
)

export const Pending = () => (
  <ModalStory>
    <DeleteApiTokenModal
      tokenName="ci-deploy"
      tokenId="tok0acmeci0000000000000000"
      isPending={true}
      error={null}
      onSubmit={noop}
    />
  </ModalStory>
)

export const WithError = () => (
  <ModalStory>
    <DeleteApiTokenModal
      tokenName="ci-deploy"
      tokenId="tok0acmeci0000000000000000"
      isPending={false}
      error={{ error: 'Token not found', description: '', user_error: true }}
      onSubmit={noop}
    />
  </ModalStory>
)
