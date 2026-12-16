import { expect, test } from 'bun:test'
import { useState, type ReactNode } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { SurfacesProvider } from '@/providers/surfaces-provider'
import {
  inviteApps,
  inviteInstalls,
  inviteRoles,
} from '@/lib/fixtures/invite-roles'
import { InviteUserModal } from './InviteUser'
import type { InviteUserValues } from './schema'

const wrapper = ({ children }: { children: ReactNode }) => (
  <MemoryRouter>
    <SurfacesProvider>{children}</SurfacesProvider>
  </MemoryRouter>
)

const base = {
  orgId: 'org-acme',
  isVisible: true,
  isPending: false,
  error: null,
  roles: inviteRoles,
}

const choose = (index: number, label: string) => {
  fireEvent.click(screen.getAllByRole('combobox')[index])
  fireEvent.click(screen.getByRole('option', { name: label }))
}

test('a catalog refresh cannot leave a removed or ineligible role submittable', async () => {
  const modal = (roles: typeof inviteRoles) => (
    <InviteUserModal {...base} roles={roles} onSubmit={() => {}} />
  )
  const { rerender } = render(modal(inviteRoles), { wrapper })
  fireEvent.change(screen.getByLabelText('Email address'), {
    target: { value: 'person@example.com' },
  })
  choose(0, 'App Editor')
  const submit = screen.getByRole('button', { name: 'Invite user' })
  await waitFor(() => expect(submit).toBeEnabled())
  rerender(
    modal(
      inviteRoles.map((role) =>
        role.system_key === 'app_editor'
          ? { ...role, assignment: { ...role.assignment, eligible: false } }
          : role
      )
    )
  )
  expect(submit).toBeDisabled()
  rerender(
    modal(inviteRoles.filter((role) => role.system_key !== 'app_editor'))
  )
  expect(submit).toBeDisabled()
  expect(screen.getByText(/no longer available to grant/)).toBeInTheDocument()
  choose(0, 'Org Reader')
  await waitFor(() => expect(submit).toBeEnabled())
})

test.each([
  ['App', 'app'],
  ['Install', 'install'],
] as const)(
  'a failed %s lookup blocks submission until retry succeeds, even with the wildcard default',
  async (scope, kind) => {
    let submitted: InviteUserValues | undefined
    const Harness = () => {
      const [failed, setFailed] = useState(true)
      return (
        <InviteUserModal
          {...base}
          resourcesError={
            failed
              ? {
                  error: 'Unavailable',
                  description: 'Try again.',
                  user_error: true,
                }
              : null
          }
          onRetryResources={() => setFailed(false)}
          onSubmit={(value) => {
            submitted = value
          }}
        />
      )
    }
    render(<Harness />, { wrapper })
    fireEvent.change(screen.getByLabelText('Email address'), {
      target: { value: 'person@example.com' },
    })
    choose(0, 'Install Editor')
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Invite user' })).toBeEnabled()
    )
    choose(1, scope)
    expect(screen.getByText(`Unable to load ${kind}s`)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Invite user' })).toBeDisabled()
    expect(screen.getAllByRole('combobox')[2]).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Invite user' })).toBeEnabled()
    )
    fireEvent.click(screen.getByRole('button', { name: 'Invite user' }))
    await waitFor(() =>
      expect(submitted).toEqual({
        email: 'person@example.com',
        roleId: 'role-install-editor',
        scopeKind: kind,
        scopeId: '*',
      })
    )
  }
)

test('same-named installs are distinguishable and searchable by app and ID, and submit the chosen ID', async () => {
  let submitted: InviteUserValues | undefined
  render(
    <InviteUserModal
      {...base}
      installs={inviteInstalls}
      onSubmit={(value) => {
        submitted = value
      }}
    />,
    { wrapper }
  )
  fireEvent.change(screen.getByLabelText('Email address'), {
    target: { value: 'person@example.com' },
  })
  choose(0, 'Install Editor')
  choose(1, 'Install')
  fireEvent.click(screen.getAllByRole('combobox')[2])
  expect(
    screen.getByRole('option', {
      name: 'acme-api / production inst-acme-api-prod',
    })
  ).toBeInTheDocument()
  expect(
    screen.getByRole('option', {
      name: 'acme-worker / production inst-acme-worker-prod',
    })
  ).toBeInTheDocument()
  const search = screen.getByPlaceholderText('Search...')
  for (const query of [
    'acme-worker',
    'app-acme-worker',
    'inst-acme-worker-prod',
  ]) {
    fireEvent.change(search, { target: { value: query } })
    expect(screen.getAllByRole('option')).toHaveLength(1)
    expect(screen.getByRole('option')).toHaveTextContent(
      'inst-acme-worker-prod'
    )
  }
  fireEvent.click(screen.getByRole('option'))
  fireEvent.click(screen.getByRole('button', { name: 'Invite user' }))
  await waitFor(() => expect(submitted?.scopeId).toBe('inst-acme-worker-prod'))
})

test('changing the role keeps the chosen scope and blocks a scope the new role does not support', async () => {
  let submitted: InviteUserValues | undefined
  render(
    <InviteUserModal
      {...base}
      apps={inviteApps}
      onSubmit={(value) => {
        submitted = value
      }}
    />,
    { wrapper }
  )
  fireEvent.change(screen.getByLabelText('Email address'), {
    target: { value: 'person@example.com' },
  })
  const invite = () => screen.getByRole('button', { name: 'Invite user' })
  choose(0, 'App Editor')
  choose(1, 'App')
  fireEvent.click(screen.getAllByRole('combobox')[2])
  fireEvent.click(screen.getByRole('option', { name: /^acme-api/ }))

  choose(0, 'Org Reader')
  expect(
    screen.getByText('Org Reader applies to organization only.')
  ).toBeInTheDocument()
  await waitFor(() => expect(invite()).toBeDisabled())

  choose(0, 'Install Editor')
  expect(screen.queryByText(/applies to .* only/)).toBeNull()
  await waitFor(() => expect(invite()).toBeEnabled())
  fireEvent.click(invite())
  await waitFor(() =>
    expect(submitted).toEqual({
      email: 'person@example.com',
      roleId: 'role-install-editor',
      scopeKind: 'app',
      scopeId: 'app-acme-api',
    })
  )
})
