export default {
  title: 'Features / API tokens / API tokens table',
}

import type { TToken } from '@/types'
import { ApiTokensTable } from './ApiTokensTable'

const mockTokens: TToken[] = [
  {
    id: 'tok0acme0000000000008f2a91',
    name: 'ci-deploy',
    account_id: 'acct_sa_1',
    account_name: 'ci-deploy-bot',
    account_email: 'ci-deploy-bot@acme.svc.nuon.co',
    account_role: 'Read-only',
    created_at: '2026-06-01T12:00:00Z',
    expires_at: '2027-06-01T12:00:00Z',
  },
  {
    id: 'tok0acme0000000000007bc340',
    name: 'release-automation',
    account_id: 'acct_sa_2',
    account_name: 'release-automation',
    account_email: 'release-automation@acme.svc.nuon.co',
    account_role: 'Admin',
    created_at: '2026-05-15T09:30:00Z',
    expires_at: '2026-08-15T09:30:00Z',
  },
]

const pagination = { hasNext: false, offset: 0, limit: 20 }
const noop = () => {}

export const RefreshFailed = () => (
  <ApiTokensTable
    orgId="org-acme"
    data={mockTokens}
    isLoading={false}
    pagination={pagination}
    error={{ error: 'Unavailable', description: '', user_error: true }}
    onRetry={noop}
  />
)

export const Default = () => (
  <ApiTokensTable
    orgId="org-acme"
    data={mockTokens}
    isLoading={false}
    pagination={pagination}
  />
)

export const Empty = () => (
  <ApiTokensTable
    orgId="org-acme"
    data={[]}
    isLoading={false}
    pagination={pagination}
  />
)

export const Loading = () => (
  <ApiTokensTable
    orgId="org-acme"
    data={[]}
    isLoading={true}
    pagination={pagination}
  />
)

export const Failed = () => (
  <ApiTokensTable
    orgId="org-acme"
    data={[]}
    isLoading={false}
    pagination={pagination}
    error={{
      error: 'Service unavailable',
      description: 'The server is temporarily unavailable. Try again.',
      user_error: true,
    }}
    onRetry={noop}
  />
)
