export default {
  title: 'Features / Service accounts / Service account detail',
}

import { Button } from '@/components/common/Button'
import { ApiTokensTable } from '@/components/api-tokens/ApiTokensTable/ApiTokensTable'
import type { TAccountAccess, TServiceAccount, TToken } from '@/types'
import { ServiceAccountAccessTable } from './ServiceAccountAccessTable'
import { ServiceAccountDetail } from './ServiceAccountDetail'

const ORG_ID = 'org-acme'

const account: TServiceAccount = {
  id: 'acc-ci-deploy',
  name: 'ci-deploy',
  email: 'svc-ci-deploy@example.com',
  account_type: 'service',
  created_at: '2026-09-01T00:00:00Z',
  updated_at: '2026-09-01T00:00:00Z',
  system_account: false,
  purposes: [],
  managed_service_account: null,
} as TServiceAccount

const managed: TServiceAccount = {
  ...account,
  id: 'acc-stack-acme-prod',
  name: 'stack-acme-prod',
  email: 'svc-stack-acme-prod@example.com',
  system_account: true,
  purposes: ['stack'],
  managed_service_account: {
    owner_type: 'install_stacks',
    owner_id: 'stk-acme-prod',
    purpose: 'stack',
    instance_key: 'default',
    owner_name: 'acme-prod',
    install_id: 'inst-acme-prod',
  },
} as TServiceAccount

const tokens: TToken[] = [
  {
    id: 'tok_1',
    name: 'github-actions',
    account_id: 'acc-ci-deploy',
    created_at: '2026-11-01T12:00:00Z',
    expires_at: '2027-11-01T12:00:00Z',
  },
  {
    id: 'tok_2',
    name: 'ci-deploy',
    account_id: 'acc-ci-deploy',
    created_at: '2026-09-02T09:30:00Z',
    expires_at: '2026-12-31T09:30:00Z',
  },
]

const role = (id: string, system_key: string, title: string) => ({
  id,
  org_id: ORG_ID,
  system_key,
  title,
  managed: true,
  workload_only: false,
})

const access: TAccountAccess = {
  account_id: 'acc-ci-deploy',
  org_id: ORG_ID,
  bindings: [
    {
      id: 'binding-app-editor',
      role_id: 'role-app-editor',
      role: role('role-app-editor', 'app_editor', 'App Editor'),
      scope_kind: 'app',
      scope_id: 'appq6xa0eykas64nq36brzt5og',
      scope_label: 'acme-api',
      status: 'valid',
      source: 'customer',
      created_at: '2026-11-15T10:00:00Z',
    },
    {
      id: 'binding-install-reader',
      role_id: 'role-install-reader',
      role: role('role-install-reader', 'install_reader', 'Install Reader'),
      scope_kind: 'install',
      scope_id: '*',
      status: 'valid',
      source: 'customer',
      created_at: '2026-11-15T10:00:00Z',
    },
    {
      id: 'binding-stale',
      role_id: 'role-install-editor',
      role: role('role-install-editor', 'install_editor', 'Install Editor'),
      scope_kind: 'install',
      scope_id: 'inl0deletedinstall000000000',
      status: 'scope_not_found',
      source: 'customer',
      created_at: '2026-10-01T10:00:00Z',
    },
  ],
  protected_bindings: [
    {
      id: 'binding-runner',
      role_id: 'role-runner',
      role: role('role-runner', 'runner', 'Runner'),
      scope_kind: 'org',
      scope_id: ORG_ID,
      status: 'valid',
      source: 'system',
      created_at: '2026-09-01T00:00:00Z',
    },
  ],
} as TAccountAccess

const roleTable = (value?: TAccountAccess, isLoading = false) => (
  <ServiceAccountAccessTable access={value} isLoading={isLoading} />
)

const tokenTable = (data: TToken[], isLoading = false) => (
  <ApiTokensTable
    forAccount
    orgId="org-acme"
    data={data}
    isLoading={isLoading}
    pagination={{ hasNext: false, offset: 0, limit: 100 }}
  />
)

const actions = {
  accessAction: <Button variant="secondary">Edit access</Button>,
  tokenAction: <Button variant="primary">Issue token</Button>,
}

export const Default = () => (
  <ServiceAccountDetail
    account={account}
    orgId={ORG_ID}
    {...actions}
    roles={roleTable(access)}
    tokens={tokenTable(tokens)}
  />
)

export const NoTokens = () => (
  <ServiceAccountDetail
    account={account}
    orgId={ORG_ID}
    {...actions}
    roles={roleTable({ ...access, bindings: [], protected_bindings: [] })}
    tokens={tokenTable([])}
  />
)

export const Managed = () => (
  <ServiceAccountDetail
    account={managed}
    orgId={ORG_ID}
    accessAction={
      <Button variant="secondary" disabled>
        Edit access
      </Button>
    }
    tokenAction={actions.tokenAction}
    roles={roleTable(access)}
    tokens={tokenTable(tokens)}
  />
)

export const Loading = () => (
  <ServiceAccountDetail
    orgId={ORG_ID}
    roles={roleTable(undefined, true)}
    tokens={tokenTable([], true)}
  />
)

export const NotFound = () => (
  <ServiceAccountDetail
    orgId={ORG_ID}
    error={{
      error: 'Not found',
      description: 'service account not found in org',
      user_error: true,
    }}
    roles={null}
    tokens={null}
  />
)
