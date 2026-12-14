import { api } from '@/lib/api'
import type {
  TInstallReconcile,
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
