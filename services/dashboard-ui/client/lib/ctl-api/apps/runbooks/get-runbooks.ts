import { api } from '@/lib/api'
import type { TPaginationParams } from '@/types'
import { buildQueryParams } from '@/utils/build-query-params'

export interface IGetRunbooks extends TPaginationParams {
  appId: string
  branch_id?: string
  orgId: string
}

export async function getRunbooks({
  appId,
  branch_id,
  orgId,
  limit,
  offset,
}: IGetRunbooks) {
  return api<TRunbook[]>({
    orgId,
    path: `apps/${appId}/runbooks${buildQueryParams({ limit, offset, branch_id })}`,
    paginated: true,
  })
}

export type TRunbook = {
  id: string
  name: string
  description?: string
  app_id?: string
  org_id?: string
  created_at?: string
  updated_at?: string
  labels?: Record<string, string>
  configs?: TRunbookConfig[]
}

export type TRunbookConfig = {
  id: string
  runbook_id?: string
  app_config_id?: string
  readme?: string
  steps?: TRunbookStep[]
  inputs?: TRunbookInput[]
  triggers?: TRunbookTrigger[]
  created_at?: string
}

export type TRunbookTriggerType = 'manual' | 'cron'

export type TRunbookTrigger = {
  id: string
  type: TRunbookTriggerType
  cron_schedule?: string
}

export type TRunbookInput = {
  id: string
  name: string
  display_name?: string
  description?: string
  default?: string
  required?: boolean
  sensitive?: boolean
  type?: string
  idx?: number
}

export type TRunbookStep = {
  id: string
  name: string
  idx?: number
  type?: string
  plan_only?: boolean
  component_name?: string
  deploy_dependents?: boolean
  tear_down_dependents?: boolean
  skip_component_deploys?: boolean
  run_lifecycle_actions?: boolean
  action_workflow_id?: string
  command?: string
  inline_contents?: string
  role?: string
  timeout?: number
  env_vars?: Record<string, string>
  trigger_id?: string
  trigger_name?: string
  event_types?: string[]
  filters?: Array<{
    from?: string
    path?: string
    op?: string
    value?: unknown
  }>
}
