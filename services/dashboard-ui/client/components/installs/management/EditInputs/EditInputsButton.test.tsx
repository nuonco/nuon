import { afterEach, expect, test } from 'bun:test'
import { cleanup, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { InstallContext } from '@/providers/install-provider'
import { SurfacesProvider } from '@/providers/surfaces-provider'
import {
  cliManagedInstall,
  dashboardNoneInstall,
  dashboardPreviousInstall,
  gitManagedInstall,
  type TManagedByInstall,
} from '@/components/installs/management/EnableConfigSync/managed-by-fixtures'
import { EditInputsButton } from './EditInputsContainer'

const noop = () => {}

const cases: {
  name: string
  install: TManagedByInstall
  expectedDisabled: boolean
}[] = [
  {
    name: 'git_managed_is_disabled',
    install: gitManagedInstall,
    expectedDisabled: true,
  },
  {
    name: 'cli_managed_is_disabled',
    install: cliManagedInstall,
    expectedDisabled: true,
  },
  {
    name: 'dashboard_with_previous_is_enabled',
    install: dashboardPreviousInstall,
    expectedDisabled: false,
  },
  {
    name: 'dashboard_none_saved_is_enabled',
    install: dashboardNoneInstall,
    expectedDisabled: false,
  },
]

afterEach(() => {
  cleanup()
})

for (const row of cases) {
  test(`EditInputsButton/${row.name}`, () => {
    render(
      <MemoryRouter>
        <SurfacesProvider>
          <InstallContext.Provider
            value={{ install: row.install, labelColors: {}, refresh: noop }}
          >
            <EditInputsButton />
          </InstallContext.Provider>
        </SurfacesProvider>
      </MemoryRouter>
    )

    const button = screen.getByRole('button', { name: /edit inputs/i })
    // Button swaps the disabled attribute for aria-disabled when a tooltip is attached.
    const isDisabled =
      button.hasAttribute('disabled') ||
      button.getAttribute('aria-disabled') === 'true'
    expect(isDisabled).toBe(row.expectedDisabled)
  })
}
