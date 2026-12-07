import { createUserJourney, updateUserJourneyStepMetadata } from '@/lib'
import type { TAccount, TAPIError } from '@/types'
import {
  PRODUCT_TOURS_JOURNEY,
  PRODUCT_TOURS_STEP,
  findToursJourney,
  parseTourProgress,
  type TTourProgress,
} from './tour-progress'

const ensureToursJourney = async (account?: TAccount | null) => {
  if (findToursJourney(account)) return
  try {
    await createUserJourney({
      body: {
        name: PRODUCT_TOURS_JOURNEY,
        title: 'Product tours',
        steps: [{ name: PRODUCT_TOURS_STEP, title: 'Progress' }],
      },
    })
  } catch (error) {
    if ((error as TAPIError)?.status !== 409) throw error
  }
}

export const saveTourProgress = async (
  account: TAccount | undefined | null,
  progress: TTourProgress
) => {
  await ensureToursJourney(account)
  return updateUserJourneyStepMetadata({
    journeyName: PRODUCT_TOURS_JOURNEY,
    stepName: PRODUCT_TOURS_STEP,
    metadata: progress,
    complete: false,
  })
}

const cacheKey = (accountId: string) => `nuon-tour-progress:${accountId}`

export const readCachedTourProgress = (
  accountId: string | undefined
): TTourProgress => {
  if (!accountId) return {}
  try {
    return parseTourProgress(
      JSON.parse(localStorage.getItem(cacheKey(accountId)) ?? '{}')
    )
  } catch {
    return {}
  }
}

export const writeCachedTourProgress = (
  accountId: string | undefined,
  progress: TTourProgress
) => {
  if (!accountId) return
  try {
    localStorage.setItem(cacheKey(accountId), JSON.stringify(progress))
  } catch {
    return
  }
}

const SESSION_KEY = 'nuon-tour-auto-started'

export const hasAutoStartedThisSession = () => {
  try {
    return sessionStorage.getItem(SESSION_KEY) === 'true'
  } catch {
    return false
  }
}

export const markAutoStartedThisSession = () => {
  try {
    sessionStorage.setItem(SESSION_KEY, 'true')
  } catch {
    return
  }
}
