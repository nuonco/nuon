export default {
  title: 'Features / Workflows / Step details / Retry step',
}

import { ModalStory } from '@/components/__stories__/helpers'
import { RetryStepModal } from './RetryStep'

const noop = () => {}

export const Default = () => (
  <ModalStory>
    <RetryStepModal isPending={false} error={null} onSubmit={noop} />
  </ModalStory>
)

export const Loading = () => (
  <ModalStory>
    <RetryStepModal isPending={true} error={null} onSubmit={noop} />
  </ModalStory>
)

export const WithError = () => (
  <ModalStory>
    <RetryStepModal
      isPending={false}
      error={{ error: 'Step cannot be retried' } as any}
      onSubmit={noop}
    />
  </ModalStory>
)

export const Reconcile = () => (
  <ModalStory>
    <RetryStepModal
      reconcileStep="Sync and plan api"
      isPending={false}
      error={null}
      onSubmit={noop}
    />
  </ModalStory>
)
