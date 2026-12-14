import { api } from '@/lib/api'
import type {
  TInstallReconcile,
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
