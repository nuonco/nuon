export default {
  title: 'Features / Team / Invited users',
}

import { useState } from 'react'
import { InvitedUsers } from './InvitedUsers'
import { inviteRoles } from '@/lib/fixtures/invite-roles'
import type { TOrgInvite } from '@/types'

const mockInvites: TOrgInvite[] = [
  {
    id: 'inv-1',
    email: 'pending@example.com',
    status: 'pending',
    role_type: 'org_admin',
  } as TOrgInvite,
  {
    id: 'inv-2',
    email: 'app-editor@example.com',
    status: 'pending',
    bindings: [
      {
        role_id: 'role-app-editor',
        scope: { kind: 'app', id: 'app-acme-api' },
      },
    ],
  } as TOrgInvite,
  {
    id: 'inv-3',
    email: 'operator@example.com',
    status: 'pending',
    bindings: [
      { role_id: 'role-install-editor', scope: { kind: 'install', id: '*' } },
    ],
  } as TOrgInvite,
]

const roleTitles = (roleType: string | undefined) =>
  (({ org_admin: 'Admin', org_support: 'Support' }) as Record<string, string>)[
    roleType ?? ''
  ] ??
  roleType ??
  '—'

export const Default = () => (
  <InvitedUsers
    invites={mockInvites}
    roles={inviteRoles}
    roleTitles={roleTitles}
    isLoading={false}
    isError={false}
  />
)

export const Empty = () => (
  <InvitedUsers
    invites={[]}
    roles={inviteRoles}
    roleTitles={roleTitles}
    isLoading={false}
    isError={false}
  />
)

export const WithAcceptedFiltered = () => (
  <InvitedUsers
    invites={[
      ...mockInvites,
      {
        id: 'inv-3',
        email: 'done@example.com',
        status: 'accepted',
        role_type: 'org_admin',
      } as TOrgInvite,
    ]}
    roles={inviteRoles}
    roleTitles={roleTitles}
    isLoading={false}
    isError={false}
  />
)

export const Error = () => (
  <InvitedUsers
    invites={[]}
    roles={inviteRoles}
    roleTitles={roleTitles}
    isLoading={false}
    isError={true}
  />
)

export const RolesError = () => {
  const [failed, setFailed] = useState(true)
  return (
    <InvitedUsers
      invites={mockInvites}
      roles={failed ? [] : inviteRoles}
      roleTitles={roleTitles}
      isLoading={false}
      isError={failed}
      errorTitle="Unable to load invite roles"
      onRetry={() => setFailed(false)}
    />
  )
}

export const Loading = () => (
  <InvitedUsers
    invites={[]}
    roles={inviteRoles}
    roleTitles={roleTitles}
    isLoading
    isError={false}
  />
)
