import { api } from '@/lib/api'
import type {
  TInstallReconcile,
  TInstallReconcileRun,
  TReconcileHistory,
  TSetInstallReconcileModeBody,
  TStartInstallReconcileBody,
  TWorkflowResponse,
} from '@/types'

export const getInstallReconcile = ({
  installId,
  orgId,
}: {
  installId: string
  orgId: string
}) =>
  api<TInstallReconcile>({
    orgId,
    path: `installs/${installId}/reconcile`,
  })

export const getReconcileCycle = (
  orgId: string,
  installId: string,
  cycleId: string
) =>
  api<TInstallReconcileRun>({
    orgId,
    path: `installs/${installId}/reconcile/cycles/${cycleId}`,
  })

export const getReconcileHistory = (
  orgId: string,
  installId: string,
  {
    resourceId,
    failures,
    summary,
  }: { resourceId?: string; failures?: boolean; summary?: boolean },
  before: string
) => {
  const params = new URLSearchParams()
  if (resourceId) params.set('resource_id', resourceId)
  if (summary) params.set('summary', 'true')
  if (failures) params.set('failures', 'true')
  if (before) params.set('before', before)
  return api<TReconcileHistory>({
    orgId,
    path: `installs/${installId}/reconcile/history?${params}`,
  })
}

export const startInstallReconcile = ({
  body,
  installId,
  orgId,
}: {
  body: TStartInstallReconcileBody
  installId: string
  orgId: string
}) =>
  api<TWorkflowResponse>({
    body,
    method: 'POST',
    orgId,
    path: `installs/${installId}/reconcile`,
  })

export const setInstallReconcileMode = ({
  body,
  installId,
  orgId,
}: {
  body: TSetInstallReconcileModeBody
  installId: string
  orgId: string
}) =>
  api<TInstallReconcile>({
    body,
    method: 'PATCH',
    orgId,
    path: `installs/${installId}/reconcile/mode`,
  })
