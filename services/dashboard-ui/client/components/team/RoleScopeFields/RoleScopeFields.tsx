import type { AnyFieldApi } from '@tanstack/react-form'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Text } from '@/components/common/Text'
import { FormSelect } from '@/components/common/form/FormSelect'
import { Select } from '@/components/common/form/Select'
import { fieldErrorMessage } from '@/components/common/form/field-error'
import type { TAPIError, TApp, TInstall, TRoleDefinitionView } from '@/types'
import {
  defaultInviteScopeId,
  defaultInviteScopeKind,
  inviteRoleOptions,
  inviteScopeOptions,
  type TInviteScopeKind,
} from '@/utils/invite-bindings'
import { humanize } from '@/utils/string-utils'
import { scopeResourceOptions } from '../scope-resource-options'

export interface IRoleScopeSources {
  roles: TRoleDefinitionView[]
  rolesLoading?: boolean
  rolesError?: TAPIError | null
  onRetryRoles?: () => void
  apps?: TApp[]
  installs?: TInstall[]
  resourcesLoading?: boolean
  resourcesError?: TAPIError | null
  onRetryResources?: () => void
  onScopeKindChange?: (kind: TInviteScopeKind) => void
}

export interface IRoleScopeFields extends IRoleScopeSources {
  orgId: string
  roleField: AnyFieldApi
  scopeKindField: AnyFieldApi
  scopeIdField: AnyFieldApi
  disabled?: boolean
}

export function splitRoleScopeSources<T extends IRoleScopeSources>({
  roles,
  rolesLoading,
  rolesError,
  onRetryRoles,
  apps,
  installs,
  resourcesLoading,
  resourcesError,
  onRetryResources,
  onScopeKindChange,
  ...rest
}: T): [IRoleScopeSources, Omit<T, keyof IRoleScopeSources>] {
  return [
    {
      roles,
      rolesLoading,
      rolesError,
      onRetryRoles,
      apps,
      installs,
      resourcesLoading,
      resourcesError,
      onRetryResources,
      onScopeKindChange,
    },
    rest,
  ]
}

export type TRoleScopeValues = {
  roleId: string
  scopeKind: TInviteScopeKind
  scopeId: string
}

const scopeSupported = (role: TRoleDefinitionView | undefined, kind: string) =>
  !role || inviteScopeOptions(role).some((option) => option.value === kind)

// Submit stays blocked while roles or the selected scope's resources are loading or failed,
// so a wildcard default never stands in for a list the user could not see. It also stays
// blocked when the role does not support the chosen scope, or the chosen app or install
// is not in the list.
export function roleScopeBlocked(
  { roleId, scopeKind, scopeId }: TRoleScopeValues,
  {
    roles,
    rolesLoading,
    rolesError,
    apps,
    installs,
    resourcesLoading,
    resourcesError,
  }: Pick<
    IRoleScopeSources,
    | 'roles'
    | 'rolesLoading'
    | 'rolesError'
    | 'apps'
    | 'installs'
    | 'resourcesLoading'
    | 'resourcesError'
  >
) {
  if (rolesLoading || rolesError) return true
  if (
    !scopeSupported(
      roles.find((role) => role.id === roleId),
      scopeKind
    )
  )
    return true
  if (scopeKind === 'org') return false
  return (
    !!resourcesLoading ||
    !!resourcesError ||
    !scopeResourceOptions(scopeKind, apps, installs).some(
      (option) => option.value === scopeId
    )
  )
}

export const RoleScopeFields = ({
  orgId,
  roleField,
  scopeKindField,
  scopeIdField,
  disabled,
  roles,
  rolesLoading,
  rolesError,
  onRetryRoles,
  apps,
  installs,
  resourcesLoading,
  resourcesError,
  onRetryResources,
  onScopeKindChange,
}: IRoleScopeFields) => {
  const roleId = (roleField.state.value as string) ?? ''
  const scopeKind = scopeKindField.state.value as TInviteScopeKind
  const selectedRole = roles.find((role) => role.id === roleId)
  const scopeOptions = inviteScopeOptions(selectedRole)
  const scopeUnsupported = !scopeSupported(selectedRole, scopeKind)
  const loadError = rolesError || (scopeKind !== 'org' && resourcesError)
  const retrying = rolesError ? rolesLoading : resourcesLoading

  const setScopeKind = (kind: TInviteScopeKind) => {
    if (kind === scopeKind) return
    scopeKindField.handleChange(kind)
    scopeIdField.handleChange(defaultInviteScopeId(kind, orgId))
    onScopeKindChange?.(kind)
  }

  const roleError = fieldErrorMessage(roleField)

  return (
    <>
      {loadError ? (
        <Banner theme="error">
          <div className="flex flex-col items-start gap-2">
            <Text>
              {rolesError
                ? 'Unable to load roles'
                : `Unable to load ${scopeKind}s`}
            </Text>
            <Text variant="subtext">
              {loadError.description || 'Try again before you continue.'}
            </Text>
            <Button
              type="button"
              disabled={retrying}
              onClick={rolesError ? onRetryRoles : onRetryResources}
            >
              {retrying ? 'Retrying...' : 'Retry'}
            </Button>
          </div>
        </Banner>
      ) : null}

      <Select
        name={roleField.name}
        value={roleId}
        onChange={(value) => {
          if (value === roleId) return
          roleField.handleChange(value)
          // Only the first choice picks a scope. Later role changes keep the scope the
          // user chose, since a different scope grants different access; an unsupported
          // one is flagged below instead.
          if (!roleId) {
            setScopeKind(
              defaultInviteScopeKind(roles.find((role) => role.id === value))
            )
          }
        }}
        error={!!roleError}
        errorMessage={roleError}
        options={inviteRoleOptions(roles)}
        disabled={disabled || rolesLoading || !!rolesError}
        placeholder={rolesLoading ? 'Loading roles...' : 'Select a role'}
        labelProps={{ labelText: 'Role' }}
        helperText={selectedRole?.description}
      />

      {selectedRole && (scopeOptions.length > 1 || scopeUnsupported) ? (
        <Select
          value={scopeKind}
          options={
            scopeUnsupported
              ? [
                  ...scopeOptions,
                  {
                    value: scopeKind,
                    label: humanize(scopeKind),
                    disabled: true,
                  },
                ]
              : scopeOptions
          }
          disabled={disabled}
          error={scopeUnsupported}
          errorMessage={
            scopeUnsupported
              ? `${selectedRole.title} applies to ${scopeOptions.map((o) => o.label.toLowerCase()).join(' or ')} only.`
              : undefined
          }
          onChange={(value) => setScopeKind(value as TInviteScopeKind)}
          labelProps={{ labelText: 'Applies to' }}
        />
      ) : null}

      {selectedRole && scopeKind !== 'org' ? (
        <FormSelect
          field={scopeIdField}
          options={scopeResourceOptions(scopeKind, apps, installs)}
          disabled={disabled || resourcesLoading || !!resourcesError}
          searchable
          placeholder={
            resourcesLoading
              ? `Loading ${scopeKind}s...`
              : `Select an ${scopeKind}`
          }
          labelProps={{
            labelText: scopeKind === 'app' ? 'App' : 'Install',
          }}
        />
      ) : null}
    </>
  )
}
