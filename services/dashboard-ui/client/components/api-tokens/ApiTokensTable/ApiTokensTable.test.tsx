import { expect, test } from 'bun:test'
import {
  QueryClient,
  QueryClientProvider,
  onlineManager,
} from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { OrgContext } from '@/providers/org-provider'
import { SurfacesProvider } from '@/providers/surfaces-provider'
import type { TOrg } from '@/types'
import { ApiTokensTableContainer } from './ApiTokensTableContainer'

test.each([
  ['org-a', undefined, 'org-b', undefined],
  ['org-a', 'account-a', 'org-a', 'account-b'],
] as const)(
  'never retains actionable tokens when switching from %s / %s to %s / %s',
  (orgId, accountId, nextOrg, nextAccount) => {
    const client = new QueryClient()
    client.setQueryData(
      ['tokens', orgId, { accountId, q: '', offset: 0 }],
      [{ id: 'token-previous', name: 'previous token' }]
    )
    const table = (id: string, account?: string) => (
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <OrgContext.Provider
            value={{ org: { id } as TOrg, refresh: () => {} }}
          >
            <SurfacesProvider>
              <ApiTokensTableContainer accountId={account} shouldPoll={false} />
            </SurfacesProvider>
          </OrgContext.Provider>
        </MemoryRouter>
      </QueryClientProvider>
    )
    // Hold the next query pending without mocking the API module for other suites.
    const online = onlineManager.isOnline()
    onlineManager.setOnline(false)
    try {
      const { rerender } = render(table(orgId, accountId))
      expect(screen.getByText('previous token')).toBeInTheDocument()
      rerender(table(nextOrg, nextAccount))
      expect(screen.queryByText('previous token')).toBeNull()
    } finally {
      client.clear()
      onlineManager.setOnline(online)
    }
  }
)
