import type { TOTELLog } from '@/types'

export interface ILiveAttempt {
  number: number
  status: string
  description?: string
  startedAt?: string
  executionNs?: number
  logs: TOTELLog[]
}
