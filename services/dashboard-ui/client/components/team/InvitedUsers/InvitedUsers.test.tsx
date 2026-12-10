import { expect, test } from 'bun:test'
import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { SurfacesProvider } from '@/providers/surfaces-provider'
import type { TOrgInvite } from '@/types'
import { InvitedUsers } from './InvitedUsers'

const invites = [
  {
    id: 'inv-1',
    email: 'app-editor@example.com',
    status: 'pending',
    bindings: [{ role_id: 'role-app-editor', scope: { kind: 'app', id: '*' } }],
  },
] as TOrgInvite[]

test('a role catalog failure keeps invite rows and actions, with its own retry', () => {
  let retried = 0
  render(
    <MemoryRouter>
      <SurfacesProvider>
        <InvitedUsers
          invites={invites}
          roles={[]}
          roleTitles={(roleType) => roleType ?? '—'}
          isLoading={false}
          isError={false}
          rolesError
          onRetryRoles={() => retried++}
        />
      </SurfacesProvider>
    </MemoryRouter>
  )
  expect(screen.getByText('app-editor@example.com')).toBeInTheDocument()
  expect(screen.getByText('Unknown role')).toBeInTheDocument()
  expect(screen.getByText('All apps · current and future')).toBeInTheDocument()
  expect(screen.getByText('Unable to load role details')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
  expect(retried).toBe(1)
})
