import { afterEach, beforeEach, expect, test } from 'bun:test'
import { act, cleanup, render, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { TVCSConnectionRepo } from '@/types'
import { useVcsRepoBrowser } from './use-vcs-repo-browser'

const quickstart = {
  name: 'quickstart',
  full_name: 'acme/quickstart',
  private: false,
  default_branch: 'main',
}
const docs = {
  name: 'docs',
  full_name: 'acme/docs',
  private: true,
  default_branch: 'develop',
}
const realFetch = globalThis.fetch
let branchNames: string[]

const json = (body: unknown) =>
  new Response(JSON.stringify(body), {
    status: 200,
    headers: {
      'content-type': 'application/json',
      'X-Nuon-Page-Next': 'false',
    },
  })

beforeEach(() => {
  branchNames = ['main', 'release', 'old']
  globalThis.fetch = Object.assign(
    async (input: Parameters<typeof fetch>[0]) => {
      const path = new URL(String(input), 'https://api.example.com').pathname
      if (path.endsWith('/repos'))
        return json({ repositories: [quickstart, docs] })
      if (path.endsWith('/branches')) {
        const repo = new URL(
          String(input),
          'https://api.example.com'
        ).searchParams.get('repo')
        const names = repo === 'docs' ? ['develop', 'main'] : branchNames
        return json(names.map((name) => ({ name })))
      }
      return json([{ id: 'vcs-acme', github_account_name: 'acme' }])
    },
    { preconnect: () => {} }
  ) as unknown as typeof fetch
})

afterEach(() => {
  cleanup()
  globalThis.fetch = realFetch
})

let latest: ReturnType<typeof useVcsRepoBrowser>

const Probe = ({ initialBranch }: { initialBranch?: string }) => {
  latest = useVcsRepoBrowser({
    orgId: 'org-acme',
    appId: 'app-acme',
    initialConnectionId: 'vcs-acme',
    initialRepo: 'acme/quickstart',
    initialRepoPrivate: true,
    initialBranch,
  })
  return null
}

const renderProbe = (initialBranch?: string) => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <Probe initialBranch={initialBranch} />
    </QueryClientProvider>
  )
  return client
}

test('loaded metadata and branch refreshes keep the saved source and chosen branch', async () => {
  const client = renderProbe('main')

  await waitFor(() => expect(latest.repos).toHaveLength(2))
  await waitFor(() => expect(latest.branches).toHaveLength(3))
  // A saved connected source stays connected even though GitHub reports the
  // repository as public; repository privacy must not decide the source type.
  expect(latest.selectedRepo?.private).toBe(true)
  expect(latest.selectedBranch).toBe('main')

  act(() => latest.setSelectedBranch('release'))
  branchNames = ['main', 'release', 'new']
  await act(() => client.invalidateQueries({ queryKey: ['app-vcs-branches'] }))

  await waitFor(() =>
    expect(latest.branches.map((b) => b.name)).toContain('new')
  )
  expect(latest.selectedBranch).toBe('release')
})

test('a saved branch restored before branches load survives, and a new repo starts on its default branch', async () => {
  renderProbe()
  act(() => latest.setSelectedBranch('release'))

  await waitFor(() => expect(latest.branches).toHaveLength(3))
  expect(latest.selectedBranch).toBe('release')

  act(() => latest.setSelectedRepo(docs as TVCSConnectionRepo))
  await waitFor(() =>
    expect(latest.branches.map((b) => b.name)).toEqual(['develop', 'main'])
  )
  expect(latest.selectedBranch).toBe('develop')
})
