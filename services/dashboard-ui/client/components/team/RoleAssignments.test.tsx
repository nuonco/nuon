import { afterEach, expect, test } from 'bun:test'
import { cleanup, render, screen } from '@testing-library/react'
import { nativeRoleBindings } from '@/lib/fixtures/role-bindings'
import { roleAssignments } from '@/utils/role-bindings'
import { RoleAssignments } from './RoleAssignments'

afterEach(cleanup)

test('renders every assignment with scope and locks only system/workload grants', () => {
  render(
    <RoleAssignments
      assignments={roleAssignments({ role_bindings: nativeRoleBindings })}
    />
  )
  expect(screen.getAllByRole('listitem')).toHaveLength(4)
  expect(screen.getByText('Org Admin')).toBeInTheDocument()
  expect(screen.getByText('app-acme-payments')).toBeInTheDocument()
  expect(screen.getByText('All installs · current and future')).toBeInTheDocument()
  expect(screen.getAllByText('System · Not editable')).toHaveLength(1)
  expect(screen.queryByRole('button', { name: /edit/i })).toBeNull()
})

test('renders the authoritative empty state', () => {
  render(<RoleAssignments assignments={[]} />)
  expect(screen.getByText('No role assignments')).toBeInTheDocument()
})

test('retains a missing-role binding with its scope and source', () => {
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
  expect(screen.getAllByRole('listitem')).toHaveLength(1)
  expect(screen.getByText('role-unavailable')).toBeInTheDocument()
  expect(screen.getByText('app-acme')).toBeInTheDocument()
  expect(screen.getByText('System · Not editable')).toBeInTheDocument()
})
