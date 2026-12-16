import { nativeRoleBindings } from '@/lib/fixtures/role-bindings'
import { roleAssignments } from '@/utils/role-bindings'
import { RoleAssignments } from './RoleAssignments'

export default { title: 'Features / Team / Role assignments' }

export const SingleApp = () => (
  <RoleAssignments
    assignments={roleAssignments({ role_bindings: [nativeRoleBindings[1]] })}
  />
)

export const MultipleScopes = () => (
  <RoleAssignments
    assignments={roleAssignments({ role_bindings: nativeRoleBindings })}
  />
)
export const ThreeRoles = () => (
  <RoleAssignments
    assignments={roleAssignments({
      role_bindings: nativeRoleBindings.slice(0, 3),
    })}
  />
)
export const Empty = () => <RoleAssignments assignments={[]} />
export const Legacy = () => (
  <RoleAssignments
    assignments={roleAssignments({
      roles: [{ role_type: 'org_admin', title: 'Admin' }],
    })}
  />
)
