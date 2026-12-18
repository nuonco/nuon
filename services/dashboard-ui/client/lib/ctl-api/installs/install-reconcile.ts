import { api } from '@/lib/api'
import type {
  TInstallReconcile,
  TInstallReconcileRun,
  TReconcileHistory,
  TFreezeHistory,
  TSetFreezeBody,
  TSetInstallReconcileModeBody,
  TStartInstallReconcileBody,
  TReconcileCycleResponse,
  TRestartInstallReconcileBody,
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
  resourceId: string | undefined,
  before: string
) => {
  const params = new URLSearchParams()
  if (resourceId) params.set('resource_id', resourceId)
  if (before) params.set('before', before)
  return api<TReconcileHistory>({
    orgId,
    path: `installs/${installId}/reconcile/cycles?${params}`,
  })
}

export const getReconcileResourceAttempts = (
  orgId: string,
  installId: string,
  resourceId: string,
  failures: boolean,
  before: string
) => {
  const params = new URLSearchParams()
  if (failures) params.set('failures', 'true')
  if (before) params.set('before', before)
  return api<TReconcileHistory>({
    orgId,
    path: `installs/${installId}/reconcile/resources/${resourceId}/attempts?${params}`,
  })
}

export const startInstallReconcile = ({
  body,
  cycleId,
  installId,
  orgId,
}: {
  installId: string
  orgId: string
} & (
  | { cycleId?: never; body: TStartInstallReconcileBody }
  | { cycleId: string; body: TRestartInstallReconcileBody }
)) =>
  api<TReconcileCycleResponse>({
    body,
    method: 'POST',
    orgId,
    path: `installs/${installId}/reconcile/cycles${cycleId ? `/${cycleId}/restart` : ''}`,
  })

export const cancelReconcileCycle = (
  orgId: string,
  installId: string,
  cycleId: string,
  workflowId: string
) =>
  api<void>({
    body: { expected_workflow_id: workflowId },
    method: 'POST',
    orgId,
    path: `installs/${installId}/reconcile/cycles/${cycleId}/cancel`,
  })

export const getReleasedFreezes = (
  orgId: string,
  installId: string,
  before: string
) =>
  api<TFreezeHistory>({
    orgId,
    path: `installs/${installId}/reconcile/freezes?${new URLSearchParams({ before })}`,
  })

export const setInstallReconcileFreeze = (
  orgId: string,
  installId: string,
  body: TSetFreezeBody
) =>
  api<TInstallReconcile>({
    body,
    method: 'POST',
    orgId,
    path: `installs/${installId}/reconcile/freezes`,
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
    path: `installs/${installId}/reconcile`,
  })
