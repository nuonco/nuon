import { afterEach, expect, test } from 'bun:test'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { nativeRoleBindings } from '@/lib/fixtures/role-bindings'
import { roleAssignments } from '@/utils/role-bindings'
import { RoleAssignments } from './RoleAssignments'

afterEach(cleanup)

test('lists broadest access first and opens and dismisses all roles', () => {
  // Put the Org Admin last so ordering is observable.
  const bindings = [...nativeRoleBindings.slice(1), nativeRoleBindings[0]]
  render(
    <RoleAssignments
      assignments={roleAssignments({ role_bindings: bindings })}
    />
  )
  const rows = screen.getAllByRole('listitem')
  expect(rows).toHaveLength(2)
  expect(rows[0]).toHaveTextContent('Org Admin· Org-wide')
  expect(rows[1]).toHaveTextContent('Install Reader· All installs')

  const more = screen.getByRole('button', {
    name: 'Show all 4 role assignments',
  })
  expect(more).toHaveTextContent('+2 more')
  expect(more).toHaveAttribute('aria-expanded', 'false')
  fireEvent.click(more)
  expect(more).toHaveAttribute('aria-expanded', 'true')
  expect(screen.getByText('App · app-acme-payments')).toBeInTheDocument()
  expect(
    screen.getByText('All installs · current and future')
  ).toBeInTheDocument()
  expect(screen.getByText('Runner (System)')).toBeInTheDocument()
  fireEvent.keyDown(screen.getByRole('region', { name: 'Role assignments' }), {
    key: 'Escape',
  })
  expect(more).toHaveAttribute('aria-expanded', 'false')
})

test('caps three roles at two rows, and a lone specific scope still offers its ID', () => {
  const { unmount } = render(
    <RoleAssignments
      assignments={roleAssignments({
        role_bindings: nativeRoleBindings.slice(0, 3),
      })}
    />
  )
  expect(screen.getAllByRole('listitem')).toHaveLength(2)
  expect(
    screen.getByRole('button', { name: 'Show all 3 role assignments' })
  ).toHaveTextContent('+1 more')
  unmount()

  render(
    <RoleAssignments
      assignments={roleAssignments({
        role_bindings: [nativeRoleBindings[1]],
      })}
    />
  )
  fireEvent.click(
    screen.getByRole('button', { name: 'Show role assignment details' })
  )
  expect(screen.getByText('App · app-acme-payments')).toBeInTheDocument()
})

test('renders the authoritative empty state', () => {
  render(<RoleAssignments assignments={[]} />)
  expect(screen.getByText('No role assignments')).toBeInTheDocument()
})

test('retains a missing-role binding with its scope and system marker', () => {
  render(
    <RoleAssignments
      assignments={roleAssignments({
        role_bindings: [
          {
            id: 'binding-missing-role',
            role_id: 'role-unavailable',
            role: null,
            scope_kind: 'app',
            scope_id: 'app-acme',
            source: 'system',
          },
        ],
      })}
    />
  )
  const row = screen.getByRole('listitem')
  expect(row).toHaveTextContent('role-unavailable· App')
  fireEvent.click(
    screen.getByRole('button', { name: 'Show role assignment details' })
  )
  expect(screen.getByText('App · app-acme')).toBeInTheDocument()
  expect(screen.getByText('System')).toBeInTheDocument()
})
