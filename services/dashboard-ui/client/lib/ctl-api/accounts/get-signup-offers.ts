import { api } from '@/lib/api'
import type { TSignupOffer } from '@/types'

export const getSignupOffers = () =>
  api<TSignupOffer[]>({
    path: `account/signup-offers`,
  })
