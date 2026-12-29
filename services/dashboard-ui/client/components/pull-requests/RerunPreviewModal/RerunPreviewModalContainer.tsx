import { useState } from 'react'
import type { IModal } from '@/components/surfaces/Modal'
import { useSurfaces } from '@/hooks/use-surfaces'
import { RerunPreviewModal } from './RerunPreviewModal'

export const RerunPreviewModalContainer = ({
  prNumber,
  onConfirm,
  ...props
}: {
  prNumber: number
  onConfirm: () => Promise<unknown>
} & IModal) => {
  const { removeModal } = useSurfaces()
  const [pending, setPending] = useState(false)

  return (
    <RerunPreviewModal
      prNumber={prNumber}
      isPending={pending}
      onConfirm={() => {
        setPending(true)
        void onConfirm()
          .then(() => removeModal(props.modalId))
          .catch(() => setPending(false))
      }}
      {...props}
    />
  )
}
