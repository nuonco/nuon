export default {
  title: 'Features / Workflows / Step details / Skip step',
}

import { ModalStory } from '@/components/__stories__/helpers'
import { SkipStepModal } from './SkipStep'

const noop = () => {}

export const Default = () => (
  <ModalStory>
    <SkipStepModal isPending={false} error={null} onSubmit={noop} />
  </ModalStory>
)

export const Loading = () => (
  <ModalStory>
    <SkipStepModal isPending={true} error={null} onSubmit={noop} />
  </ModalStory>
)

export const WithError = () => (
  <ModalStory>
    <SkipStepModal
      isPending={false}
      error={{ error: 'Step cannot be skipped at this time' } as any}
      onSubmit={noop}
    />
  </ModalStory>
)

export const Reconcile = () => (
  <ModalStory>
    <SkipStepModal
      reconcileStep="Sync and plan api"
      isPending={false}
      error={null}
      onSubmit={noop}
    />
  </ModalStory>
)
