export default {
  title: 'Features / Team / Role and scope fields',
}

import { useForm } from '@tanstack/react-form'
import { useState } from 'react'
import {
  inviteApps,
  inviteInstalls,
  inviteRoles,
} from '@/lib/fixtures/invite-roles'
import type { TInviteScopeKind } from '@/utils/invite-bindings'
import { RoleScopeFields, type IRoleScopeSources } from './RoleScopeFields'

const Harness = (sources: Partial<IRoleScopeSources>) => {
  const [, setScopeKind] = useState<TInviteScopeKind>('org')
  const form = useForm({
    defaultValues: { roleId: '', scopeKind: 'org', scopeId: 'org-acme' },
  })
  return (
    <div className="flex max-w-xl flex-col gap-6 p-6">
      <form.Field name="roleId">
        {(roleField) => (
          <form.Field name="scopeKind">
            {(scopeKindField) => (
              <form.Field name="scopeId">
                {(scopeIdField) => (
                  <RoleScopeFields
                    orgId="org-acme"
                    roleField={roleField}
                    scopeKindField={scopeKindField}
                    scopeIdField={scopeIdField}
                    roles={inviteRoles}
                    apps={inviteApps}
                    installs={inviteInstalls}
                    onScopeKindChange={setScopeKind}
                    {...sources}
                  />
                )}
              </form.Field>
            )}
          </form.Field>
        )}
      </form.Field>
    </div>
  )
}

export const Default = () => <Harness />

export const LoadingRoles = () => <Harness roles={[]} rolesLoading />

export const RolesFailed = () => (
  <Harness
    roles={[]}
    rolesError={{
      error: 'Service unavailable',
      description: 'The server is temporarily unavailable. Try again.',
      user_error: true,
    }}
    onRetryRoles={() => {}}
  />
)
