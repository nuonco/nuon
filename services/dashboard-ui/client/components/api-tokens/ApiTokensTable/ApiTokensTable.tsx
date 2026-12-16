import { useMemo } from 'react'
import type { ColumnDef } from '@tanstack/react-table'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Dropdown } from '@/components/common/Dropdown'
import { ClickToCopyButton } from '@/components/common/ClickToCopy'
import { Icon } from '@/components/common/Icon'
import { Link } from '@/components/common/Link'
import { Menu } from '@/components/common/Menu'
import { Table } from '@/components/common/Table'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { useShowIds } from '@/hooks/use-show-ids'
import type { TAPIError, TToken } from '@/types'
import { DeleteApiTokenButton } from '@/components/api-tokens/DeleteApiToken'

export const API_TOKENS_TABLE_LIMIT = 20

const TokenId = ({ id }: { id: string }) => {
  const showIds = useShowIds()
  return (
    <Text
      flex
      className="items-center gap-1"
      variant="subtext"
      family="mono"
      theme="neutral"
    >
      {showIds || id.length <= 6 ? id : `…${id.slice(-6)}`}
      <ClickToCopyButton
        textToCopy={id}
        aria-label="Copy full token ID"
        className="border-0 p-0.5"
      />
    </Text>
  )
}

const ActionCell = ({ token }: { token: TToken }) => (
  <Dropdown
    id={`action-${token.id}`}
    buttonText={<Icon variant="DotsThreeIcon" size={20} weight="bold" />}
    hideIcon
    variant="ghost"
    buttonClassName="!p-1"
    alignment="right"
  >
    <Menu>
      <span>
        <DeleteApiTokenButton token={token} isMenuButton />
      </span>
    </Menu>
  </Dropdown>
)

export const ApiTokensTable = ({
  data,
  isLoading,
  pagination,
  orgId,
  error,
  isRetrying,
  onRetry,
  forAccount = false,
}: {
  data: TToken[]
  isLoading: boolean
  pagination: { hasNext: boolean; offset: number; limit: number }
  orgId: string
  error?: TAPIError | null
  isRetrying?: boolean
  onRetry?: () => void
  // One account's tokens: its name and live access are already on the page.
  forAccount?: boolean
}) => {
  const columns: ColumnDef<TToken>[] = useMemo(
    () => [
      {
        header: 'Name',
        accessorKey: 'name',
        cell: (props) => (
          <div className="flex flex-col">
            <Text variant="body" weight="strong">
              {props.getValue<string>() || 'Unnamed token'}
            </Text>
            {props.row.original.id ? (
              <TokenId id={props.row.original.id} />
            ) : null}
          </div>
        ),
      },
      {
        id: 'account',
        header: 'Account',
        cell: (props) => {
          const token = props.row.original
          return (
            <div className="flex flex-col">
              {token.account_id ? (
                <Link
                  href={`/${orgId}/settings/service-accounts/${token.account_id}`}
                >
                  {token.account_name ||
                    token.account_email ||
                    token.account_id}
                </Link>
              ) : (
                <Text variant="body">{token.account_name || '—'}</Text>
              )}
              {token.account_email ? (
                <Text variant="subtext" theme="neutral">
                  {token.account_email}
                </Text>
              ) : null}
            </div>
          )
        },
      },
      {
        header: 'Created',
        accessorKey: 'created_at',
        cell: (props) => (
          <Time time={props.getValue<string>()} format="relative" />
        ),
      },
      {
        header: 'Expires',
        accessorKey: 'expires_at',
        cell: (props) => (
          <Time time={props.getValue<string>()} format="short-datetime" />
        ),
      },
      {
        id: 'action',
        header: 'Action',
        cell: (props) => <ActionCell token={props.row.original} />,
      },
    ],
    [orgId]
  )

  const warning = error ? (
    <Banner
      theme={data.length ? 'warn' : 'error'}
      className={data.length ? 'mb-4' : undefined}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-col gap-1">
          <Text weight="strong">
            {data.length ? 'Unable to refresh tokens' : 'Unable to load tokens'}
          </Text>
          <Text variant="subtext">
            {data.length
              ? 'Showing previously loaded tokens.'
              : error.description || error.error || 'Try again.'}
          </Text>
        </div>
        {onRetry ? (
          <Button type="button" disabled={isRetrying} onClick={onRetry}>
            {isRetrying ? 'Retrying...' : 'Retry'}
          </Button>
        ) : null}
      </div>
    </Banner>
  ) : null
  if (warning && !data.length) return warning

  return (
    <>
      {warning}
      <Table<TToken>
        tableId="api-tokens"
        columns={
          forAccount
            ? columns.filter((column) => column.id !== 'account')
            : columns
        }
        data={data}
        isLoading={isLoading}
        pagination={pagination}
        enableSearch={!forAccount}
        searchPlaceholder="Search tokens"
        emptyStateProps={
          forAccount
            ? {
                emptyTitle: 'No tokens yet',
                emptyMessage:
                  'Issue a token when a system needs to authenticate as this account.',
              }
            : {
                emptyTitle: 'No API tokens yet',
                emptyMessage:
                  'Create a token to access the Nuon API for this org.',
              }
        }
      />
    </>
  )
}
