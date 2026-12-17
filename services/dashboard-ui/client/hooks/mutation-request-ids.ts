import type { TAPIError } from '@/types'

// Keep the ID across remounts if the server may already have accepted the request.
export const mutationRequestIds = () => {
  const ids = new Map<string, string>()
  return {
    get(key: string) {
      const id = ids.get(key) ?? crypto.randomUUID()
      ids.set(key, id)
      return id
    },
    settle(key: string, error?: TAPIError) {
      if (
        !error ||
        (error.status &&
          error.status >= 400 &&
          error.status < 500 &&
          error.status !== 408)
      )
        ids.delete(key)
    },
  }
}
