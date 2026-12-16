import { useNavigate } from 'react-router'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Dropdown } from '@/components/common/Dropdown'
import { Icon } from '@/components/common/Icon'
import { Menu } from '@/components/common/Menu'
import { ApiTokensTable } from '@/components/api-tokens/ApiTokensTable/ApiTokensTable'
import { EditAccessButton } from '@/components/team/EditAccess'
import { getAccountAccess, getServiceAccount, listTokens } from '@/lib'
import type { TAPIError } from '@/types'
import { MANAGE_REASONS } from '@/utils/access-draft'
import { DeleteServiceAccountButton } from '../DeleteServiceAccount'
import { RenameServiceAccountButton } from '../RenameServiceAccount'
import { CreateServiceAccountTokenButton } from '../ServiceAccountToken'
import { ServiceAccountAccessTable } from './ServiceAccountAccessTable'
import { ServiceAccountDetail } from './ServiceAccountDetail'

const TOKENS_LIMIT = 100

export const useServiceAccount = (orgId?: string, accountId?: string) =>
  useQuery({
    queryKey: ['service-accounts', orgId, 'detail', accountId],
    queryFn: () => getServiceAccount({ orgId: orgId!, accountId: accountId! }),
    enabled: !!orgId && !!accountId,
  })

export const ServiceAccountDetailContainer = ({
  orgId,
  accountId,
}: {
  orgId: string
  accountId: string
}) => {
  const navigate = useNavigate()
  const accountQuery = useServiceAccount(orgId, accountId)
  const account = accountQuery.data
  const managed = !!account?.managed_service_account
  const lockedReason = managed
    ? { disabled: true, tooltipProps: { tipContent: 'Managed by Nuon' } }
    : {}

  const accessQuery = useQuery({
    queryKey: ['service-accounts', orgId, 'access', accountId],
    queryFn: async () => (await getAccountAccess({ orgId, accountId })).data,
    enabled: !!orgId && !!accountId && !!account,
  })
  const manage = accessQuery.data?.manage
  const editLocked = managed
    ? lockedReason
    : manage && !manage.allowed
      ? {
          disabled: true,
          tooltipProps: {
            tipContent:
              MANAGE_REASONS[manage.reason ?? ''] ??
              'You can’t change this account’s access.',
          },
        }
      : {}

  const tokensQuery = useQuery({
    queryKey: ['tokens', orgId, { accountId }],
    queryFn: () => listTokens({ orgId, accountId, limit: TOKENS_LIMIT }),
    enabled: !!orgId && !!accountId && !!account,
    placeholderData: keepPreviousData,
  })

  return (
    <ServiceAccountDetail
      account={account}
      orgId={orgId}
      error={accountQuery.error as TAPIError | null}
      actions={
        account ? (
          <Dropdown
            id="service-account-actions"
            aria-label="Service account actions"
            buttonText={<Icon variant="DotsThreeIcon" size={20} />}
            hideIcon
            variant="ghost"
            alignment="right"
          >
            <Menu className="w-56">
              <span>
                <RenameServiceAccountButton
                  account={account}
                  isMenuButton
                  {...lockedReason}
                />
              </span>
              <span>
                <DeleteServiceAccountButton
                  account={account}
                  isMenuButton
                  onDeleted={() =>
                    navigate(`/${orgId}/settings/service-accounts`)
                  }
                  {...lockedReason}
                />
              </span>
            </Menu>
          </Dropdown>
        ) : null
      }
      accessAction={
        account ? (
          <EditAccessButton
            account={account}
            variant="secondary"
            className=""
            {...editLocked}
          />
        ) : null
      }
      tokenAction={
        account ? (
          <CreateServiceAccountTokenButton
            account={account}
            variant="primary"
            className=""
          />
        ) : null
      }
      roles={
        <ServiceAccountAccessTable
          access={accessQuery.data}
          isLoading={accessQuery.isLoading}
          error={accessQuery.error as TAPIError | null}
        />
      }
      tokens={
        <ApiTokensTable
          forAccount
          data={tokensQuery.data ?? []}
          isLoading={tokensQuery.isLoading}
          pagination={{ hasNext: false, offset: 0, limit: TOKENS_LIMIT }}
        />
      }
    />
  )
}
