import { api } from '@/lib/api'
import type { TOrgInvite, TOrgInviteBinding } from '@/types'

export type TInviteUserBody = {
  email: string
  role_type?: string
}

export const inviteUser = ({
  body,
  orgId,
}: {
  body: TInviteUserBody
  orgId: string
}) =>
  api<TOrgInvite>({
    body,
    method: 'POST',
    orgId,
    path: `orgs/current/invites`,
  })

export const inviteUserScoped = ({
  body,
  orgId,
}: {
  body: { email: string; bindings: TOrgInviteBinding[] }
  orgId: string
}) =>
  api<TOrgInvite>({
    body,
    method: 'POST',
    orgId,
    path: `orgs/current/invites/scoped`,
  })
