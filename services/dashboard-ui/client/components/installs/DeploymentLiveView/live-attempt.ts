import type { TOTELLog, TWorkflowStep } from '@/types'

export interface ILiveAttempt {
  step?: TWorkflowStep
  number: number
  status: string
  description?: string
  startedAt?: string
  executionNs?: number
  logs: TOTELLog[]
}
