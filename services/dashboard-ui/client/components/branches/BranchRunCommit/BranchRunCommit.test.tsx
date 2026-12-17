import { afterEach, expect, test } from 'bun:test'
import { cleanup, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { BranchRunCommit } from './BranchRunCommit'

afterEach(cleanup)

test('hides the commit SHA when a commit message is present', () => {
  render(
    <MemoryRouter>
      <BranchRunCommit
        status="success"
        href="/runs/wf-1"
        message="Upgrade redis to 7.2"
        author="Avery Chen"
        sha="a1b2c3d4e5f6"
        repo="acme/platform"
      />
    </MemoryRouter>
  )

  expect(screen.getByRole('link', { name: 'Upgrade redis to 7.2' })).toBeTruthy()
  expect(screen.getByText('Avery Chen')).toBeTruthy()
  expect(screen.queryByText(/a1b2c3d/)).toBeNull()
})

test('falls back to the commit SHA when no commit message exists', () => {
  render(
    <MemoryRouter>
      <BranchRunCommit
        status="success"
        href="/runs/wf-2"
        message="   "
        sha="deadbeef1234"
        repo="acme/platform"
      />
    </MemoryRouter>
  )

  expect(screen.getByText('deadbee')).toBeTruthy()
  expect(screen.getByRole('link', { name: 'View run' })).toBeTruthy()
})

test('inline variant hides the SHA when a commit message is present and falls back otherwise', () => {
  const { rerender } = render(
    <MemoryRouter>
      <BranchRunCommit
        displayVariant="inline"
        status="success"
        href="/runs/wf-3"
        message="Fix ingress timeout"
        sha="123456789abc"
        repo="acme/platform"
      />
    </MemoryRouter>
  )

  expect(screen.getByRole('link', { name: 'Fix ingress timeout' })).toBeTruthy()
  expect(screen.queryByText(/1234567/)).toBeNull()

  rerender(
    <MemoryRouter>
      <BranchRunCommit
        displayVariant="inline"
        status="success"
        href="/runs/wf-3"
        sha="123456789abc"
        repo="acme/platform"
      />
    </MemoryRouter>
  )

  expect(screen.getByText('1234567')).toBeTruthy()
})

test('renders only the first line of a multi-line commit message and puts the full message in a tooltip', () => {
  render(
    <MemoryRouter>
      <BranchRunCommit
        status="success"
        href="/runs/wf-4"
        message={'Add cache component\n\nIncludes per-group override folders.'}
        author="Avery Chen"
        sha="a1b2c3d4e5f6"
      />
    </MemoryRouter>
  )

  const link = screen.getByRole('link', { name: 'Add cache component' })
  expect(link.textContent).toBe('Add cache component')
  expect(screen.getByRole('tooltip').textContent).toContain(
    'Includes per-group override folders.'
  )
})

test('trims leading newlines before extracting the commit subject', () => {
  render(
    <MemoryRouter>
      <BranchRunCommit
        status="success"
        href="/runs/wf-5"
        message={'\n\nFix leading newline subject\n\nBody text'}
        sha="a1b2c3d4e5f6"
      />
    </MemoryRouter>
  )

  expect(
    screen.getByRole('link', { name: 'Fix leading newline subject' })
  ).toBeTruthy()
  expect(screen.queryByText(/a1b2c3d/)).toBeNull()
})
