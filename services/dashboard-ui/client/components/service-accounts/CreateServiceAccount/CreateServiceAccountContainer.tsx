import { useState } from 'react'
import { useNavigate } from 'react-router'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Button, type IButtonAsButton } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { Toast } from '@/components/surfaces/Toast'
import { useOrg } from '@/hooks/use-org'
import { useRoleDefinitions } from '@/hooks/use-roles'
import { useScopeResources } from '@/hooks/use-scope-resources'
import { useToast } from '@/hooks/use-toast'
import { useSurfaces } from '@/hooks/use-surfaces'
import { createServiceAccount } from '@/lib'
import type { TInviteScopeKind } from '@/utils/invite-bindings'
import { CreateServiceAccountModal } from './CreateServiceAccount'
import type { CreateServiceAccountValues } from './schema'

const CreateServiceAccountModalContainer = (props: Record<string, any>) => {
  const { org } = useOrg()
  const { removeModal } = useSurfaces()
  const { addToast } = useToast()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [scopeKind, setScopeKind] = useState<TInviteScopeKind>('org')
  const rolesQuery = useRoleDefinitions()
  const resources = useScopeResources(scopeKind)

  const { mutate, isPending, error } = useMutation({
    mutationFn: ({
      name,
      roleId,
      scopeKind,
      scopeId,
    }: CreateServiceAccountValues) =>
      createServiceAccount({
        body: {
          name: name.trim(),
          bindings: [
            { role_id: roleId, scope: { kind: scopeKind, id: scopeId } },
          ],
        },
        orgId: org.id,
      }),
    onSuccess: (account, { name }) => {
      queryClient.invalidateQueries({ queryKey: ['service-accounts', org.id] })
      addToast(
        <Toast heading="Service account created" theme="success">
          <Text>
            Created {name} for {org.name}.
          </Text>
        </Toast>
      )
      removeModal(props.modalId)
      navigate(`/${org.id}/settings/service-accounts/${account.id}`)
    },
  })

  return (
    <CreateServiceAccountModal
      orgId={org?.id ?? ''}
      roles={rolesQuery.data ?? []}
      rolesLoading={!rolesQuery.data && rolesQuery.isFetching}
      rolesError={rolesQuery.data ? null : rolesQuery.error}
      onRetryRoles={() => void rolesQuery.refetch()}
      {...resources}
      onScopeKindChange={setScopeKind}
      isPending={isPending}
      error={error}
      onSubmit={(values) => mutate(values)}
      {...props}
    />
  )
}

export const CreateServiceAccountButton = ({
  ...props
}: Omit<IButtonAsButton, 'children'>) => {
  const { addModal } = useSurfaces()
  const modal = <CreateServiceAccountModalContainer />

  return (
    <Button variant="secondary" onClick={() => addModal(modal)} {...props}>
      <Icon variant="PlusIcon" />
      Create service account
    </Button>
  )
}
