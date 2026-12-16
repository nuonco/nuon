import { useId, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, type IButtonAsButton } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { Toast } from '@/components/surfaces/Toast'
import { useOrg } from '@/hooks/use-org'
import { useScopeResources } from '@/hooks/use-scope-resources'
import { useSurfaces } from '@/hooks/use-surfaces'
import { useToast } from '@/hooks/use-toast'
import { getAccountAccess, listRoleDefinitions, setAccountAccess } from '@/lib'
import type { TAccount, TAPIError, TServiceAccount } from '@/types'
import {
  draftRequest,
  isAccessConflict,
  type TAccessDraftRow,
  type TAccessError,
} from '@/utils/access-draft'
import type { TInviteScopeKind } from '@/utils/invite-bindings'
import { EditAccessModal } from './EditAccess'

const EditAccessModalContainer = ({
  account,
  ...props
}: { account: TAccount | TServiceAccount } & Record<string, any>) => {
  const { org } = useOrg()
  const { removeModal } = useSurfaces()
  const { addToast } = useToast()
  const queryClient = useQueryClient()
  const [scopeKind, setScopeKind] = useState<TInviteScopeKind>('org')
  const [conflict, setConflict] = useState(false)
  const accountId = account.id ?? ''
  const accountLabel = account.name || account.email || accountId

  const editorId = useId()
  const resources = useScopeResources(scopeKind)
  // One immutable review snapshot per open editor. Refresh only on conflict or retry.
  const accessQuery = useQuery({
    queryKey: ['account-access', org?.id, accountId, editorId],
    queryFn: async () => {
      const orgId = org.id
      const [{ data, headers }, roles] = await Promise.all([
        getAccountAccess({ accountId, orgId }),
        queryClient.fetchQuery({
          queryKey: ['role-definitions', orgId],
          queryFn: () => listRoleDefinitions({ orgId }),
          staleTime: 0,
        }),
      ])
      if (
        !headers.etag ||
        !data?.revision ||
        !data.catalog_revision ||
        !roles?.length ||
        roles.some(
          (role) => role.assignment?.catalog_revision !== data.catalog_revision
        )
      ) {
        throw new Error(
          'Access and role definitions are out of sync. Retry to load the latest versions.'
        )
      }
      return { access: data, roles, etag: headers.etag }
    },
    enabled: !!org?.id && !!accountId,
    staleTime: Infinity,
    gcTime: 0,
    retry: 1,
  })
  const snapshot = accessQuery.data

  const { mutate, isPending, error, variables } = useMutation<
    unknown,
    TAccessError,
    TAccessDraftRow[]
  >({
    mutationFn: (rows) =>
      setAccountAccess({
        accountId,
        etag: snapshot!.etag,
        orgId: org.id,
        body: draftRequest(rows, snapshot!.access.catalog_revision!).body,
      }),
    onMutate: () => setConflict(false),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['org-accounts', org?.id] })
      queryClient.invalidateQueries({ queryKey: ['service-accounts', org?.id] })
      queryClient.invalidateQueries({
        queryKey: ['service-account', org?.id, accountId],
      })
      addToast(
        <Toast heading="Access updated" theme="success">
          <Text>Updated access for {accountLabel}.</Text>
        </Toast>
      )
      removeModal(props.modalId)
    },
    onError: (err) => {
      if (!isAccessConflict(err)) return
      setConflict(true)
      void accessQuery.refetch()
    },
  })

  return (
    <EditAccessModal
      key={org?.id}
      accountLabel={accountLabel}
      orgId={org?.id ?? ''}
      access={snapshot?.access}
      accessLoading={accessQuery.isFetching}
      accessError={
        accessQuery.error instanceof Error
          ? {
              error: 'Unable to load access',
              description: accessQuery.error.message,
              user_error: false,
            }
          : (accessQuery.error as TAPIError | null)
      }
      onRetryAccess={() => void accessQuery.refetch()}
      roles={snapshot?.roles ?? []}
      {...resources}
      onScopeKindChange={setScopeKind}
      isPending={isPending}
      submittedRows={variables}
      error={isAccessConflict(error) ? null : error}
      conflict={conflict}
      onSave={(rows) => mutate(rows)}
      {...props}
    />
  )
}

export const EditAccessButton = ({
  account,
  ...props
}: { account: TAccount | TServiceAccount } & Omit<
  IButtonAsButton,
  'children'
>) => {
  const { addModal } = useSurfaces()

  return (
    <Button
      variant="ghost"
      className="!p-2 w-full justify-between"
      onClick={() => addModal(<EditAccessModalContainer account={account} />)}
      {...props}
    >
      Edit access
      {props?.isMenuButton ? <Icon variant="UserCheckIcon" /> : null}
    </Button>
  )
}
