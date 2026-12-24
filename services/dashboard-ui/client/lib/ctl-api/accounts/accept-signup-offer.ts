import { api } from '@/lib/api'
import type { TOrgSignupOffer } from '@/types'

export const acceptSignupOffer = ({ offerId }: { offerId: string }) =>
  api<TOrgSignupOffer>({
    method: 'POST',
    path: `account/signup-offers/${offerId}/accept`,
  })
