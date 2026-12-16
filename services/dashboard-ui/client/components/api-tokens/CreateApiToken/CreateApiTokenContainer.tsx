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
import { createServiceAccount, createToken } from '@/lib'
import type { TInviteScopeKind } from '@/utils/invite-bindings'
import { CreateApiTokenModal } from './CreateApiToken'
import type { CreateApiTokenValues } from './schema'

const CreateApiTokenModalContainer = (props: Record<string, any>) => {
  const { org } = useOrg()
  const { removeModal } = useSurfaces()
  const { addToast } = useToast()
  const queryClient = useQueryClient()
  const [scopeKind, setScopeKind] = useState<TInviteScopeKind>('org')
  const rolesQuery = useRoleDefinitions()
  const resources = useScopeResources(scopeKind)
  const [createdToken, setCreatedToken] = useState<string | null>(null)
  const navigate = useNavigate()
  const [createdAccount, setCreatedAccount] = useState<{
    id: string
    name: string
  } | null>(null)

  const { mutate, isPending, error } = useMutation({
    mutationFn: async ({
      name,
      duration,
      roleId,
      scopeKind,
      scopeId,
    }: CreateApiTokenValues) => {
      name = name.trim()
      const account = await createServiceAccount({
        body: {
          name,
          bindings: [
            { role_id: roleId, scope: { kind: scopeKind, id: scopeId } },
          ],
        },
        orgId: org.id,
      })
      setCreatedAccount({ id: account.id!, name })
      queryClient.invalidateQueries({ queryKey: ['service-accounts', org?.id] })
      return createToken({
        body: { account_id: account.id!, name, duration },
        orgId: org.id,
      })
    },
    onSuccess: (data, { name }) => {
      queryClient.invalidateQueries({ queryKey: ['tokens', org?.id] })
      setCreatedToken(data?.token ?? null)
      addToast(
        <Toast heading="Token created" theme="success">
          <Text>
            API token {name} was created for {org.name}.
          </Text>
        </Toast>
      )
    },
  })

  return (
    <CreateApiTokenModal
      isPending={isPending}
      error={error}
      createdAccount={createdAccount}
      createdToken={createdToken}
      orgId={org?.id ?? ''}
      roles={rolesQuery.data ?? []}
      rolesLoading={!rolesQuery.data && rolesQuery.isFetching}
      rolesError={rolesQuery.data ? null : rolesQuery.error}
      onRetryRoles={() => void rolesQuery.refetch()}
      {...resources}
      onScopeKindChange={setScopeKind}
      onSubmit={(values) => mutate(values)}
      onDone={() => removeModal(props.modalId)}
      onOpenAccount={() => {
        removeModal(props.modalId)
        navigate(`/${org.id}/settings/service-accounts/${createdAccount?.id}`)
      }}
      {...props}
    />
  )
}

export const CreateApiTokenButton = ({
  ...props
}: Omit<IButtonAsButton, 'children'>) => {
  const { addModal } = useSurfaces()
  const modal = <CreateApiTokenModalContainer />

  return (
    <Button variant="secondary" onClick={() => addModal(modal)} {...props}>
      <Icon variant="PlusIcon" />
      Create token
    </Button>
  )
}
