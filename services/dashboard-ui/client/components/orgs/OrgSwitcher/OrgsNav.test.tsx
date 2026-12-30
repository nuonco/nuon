import { afterEach, expect, mock, test } from 'bun:test'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import type { TOrg } from '@/types'
import { OrgsNav } from './OrgsNav'

afterEach(() => {
  cleanup()
})

const mockOrgs = [
  { id: 'org-1', name: 'Acme One' },
  { id: 'org-2', name: 'Acme Two' },
  { id: 'org-3', name: 'Acme Three' },
] as TOrg[]

test('renders favorited orgs first while preserving relative order', () => {
  render(
    <MemoryRouter>
      <OrgsNav
        orgs={mockOrgs}
        favoriteOrgIds={['org-3']}
        onToggleFavorite={() => {}}
        isLoading={false}
        searchTerm=""
        onSearchChange={() => {}}
        onLoadMore={() => {}}
        showSearch={false}
        showLoadMore={false}
      />
    </MemoryRouter>
  )

  const links = screen.getAllByRole('link')
  expect(links.map((l) => l.getAttribute('href'))).toEqual([
    '/org-3',
    '/org-1',
    '/org-2',
  ])
})

test('toggles favorite state when star button is clicked', () => {
  const onToggleFavorite = mock(() => {})
  render(
    <MemoryRouter>
      <OrgsNav
        orgs={mockOrgs}
        favoriteOrgIds={['org-2']}
        onToggleFavorite={onToggleFavorite}
        isLoading={false}
        searchTerm=""
        onSearchChange={() => {}}
        onLoadMore={() => {}}
        showSearch={false}
        showLoadMore={false}
      />
    </MemoryRouter>
  )

  const removeBtn = screen.getByRole('button', {
    name: 'Remove Acme Two from favorites',
  })
  expect(removeBtn.getAttribute('aria-pressed')).toBe('true')
  fireEvent.click(removeBtn)
  expect(onToggleFavorite).toHaveBeenCalledWith('org-2')

  const addBtn = screen.getByRole('button', {
    name: 'Add Acme One to favorites',
  })
  expect(addBtn.getAttribute('aria-pressed')).toBe('false')
  fireEvent.click(addBtn)
  expect(onToggleFavorite).toHaveBeenCalledWith('org-1')
})
