import { expect, spyOn, test } from 'bun:test'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router'
import { unappliedResource } from '@/components/__fixtures__/install-alignment'
import { useSurfaces } from '@/hooks/use-surfaces'
import {
  DashboardPreferencesContext,
  type IDashboardPreferencesContext,
} from '@/providers/dashboard-preferences-provider'
import { InstallContext } from '@/providers/install-provider'
import { OrgContext } from '@/providers/org-provider'
import { SurfacesProvider } from '@/providers/surfaces-provider'
import type { TInstall, TInstallResourceChanges, TOrg } from '@/types'
import { DriftResourceCard } from '../DriftResourceCard'
import { DriftChangesPanel } from './DriftChangesPanel'

test('change details are fetched only on demand, paginate independently, and mask values', async () => {
  const requests: string[] = []
  const fetch = spyOn(globalThis, 'fetch').mockImplementation(
    Object.assign(
      async (url: RequestInfo | URL) => {
        requests.push(String(url))
        const offset = Number(
          new URL(String(url), 'http://localhost').searchParams.get('offset')
        )
        const body: TInstallResourceChanges = {
          resource_id: 'ic-api',
          inputs_state: 'changed',
          outputs_state: 'unknown',
          total: 21,
          changes: [
            {
              kind: 'input',
              name: offset ? 'last_entry' : 'api_key',
              old: 'secret-old',
              new: 'secret-new',
              old_present: true,
              new_present: false,
              masked: true,
            },
            {
              kind: 'output',
              name: 'components.database.outputs.endpoint',
              old: 'old.example.com',
              new: 'db.example.com',
              old_present: true,
              new_present: true,
              masked: false,
              source_component_id: 'cmp-database',
              source_deploy_id: 'dpl-upstream',
            },
          ],
        }
        return new Response(JSON.stringify(body), {
          headers: { 'Content-Type': 'application/json' },
        })
      },
      { preconnect: globalThis.fetch.preconnect }
    )
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  const preferences: IDashboardPreferencesContext = {
    showIds: false,
    setShowIds: () => {},
    isStatusBarEnabled: true,
    setIsStatusBarEnabled: () => {},
    isInstallsTabEnabled: true,
    setIsInstallsTabEnabled: () => {},
    diffViewer: 'legacy',
    setDiffViewer: () => {},
    diffWrap: 'scroll',
    setDiffWrap: () => {},
    diffView: 'unified',
    setDiffView: () => {},
    planSections: 'collapsed',
    setPlanSections: () => {},
    tableVersion: 'legacy',
    setTableVersion: () => {},
    resetPreferences: () => {},
  }

  const Card = () => {
    const { addPanel } = useSurfaces()
    return (
      <DriftResourceCard
        resource={unappliedResource({ inputs_state: 'unknown' })}
        onViewChanges={() =>
          addPanel(<DriftChangesPanel resourceId="ic-api" resourceName="api" />)
        }
      />
    )
  }
  const view = render(
    <MemoryRouter initialEntries={['/resources/components?offset=40']}>
      <QueryClientProvider client={client}>
        <OrgContext.Provider
          value={{ org: { id: 'org-acme' } as TOrg, refresh: () => {} }}
        >
          <InstallContext.Provider
            value={{
              install: { id: 'install-acme' } as TInstall,
              labelColors: {},
              refresh: () => {},
            }}
          >
            <DashboardPreferencesContext.Provider value={preferences}>
              <SurfacesProvider>
                <Card />
              </SurfacesProvider>
            </DashboardPreferencesContext.Provider>
          </InstallContext.Provider>
        </OrgContext.Provider>
      </QueryClientProvider>
    </MemoryRouter>
  )
  try {
    expect(requests).toHaveLength(0)
    expect(screen.queryByRole('table')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'View changes' }))
    await screen.findByText('api_key')
    expect(requests).toHaveLength(1)
    expect(requests[0]).toBe(
      '/v1/installs/install-acme/resources/ic-api/changes?offset=0&limit=20'
    )
    expect(screen.getAllByText('********')).toHaveLength(1)
    expect(screen.getByText('Removed')).toBeTruthy()
    expect(screen.getByRole('region', { name: 'Inputs' })).toBeTruthy()
    expect(screen.getByRole('region', { name: 'Outputs' })).toBeTruthy()
    expect(screen.queryByRole('columnheader', { name: 'Kind' })).toBeNull()
    expect(
      screen.getByRole('link', { name: 'View deploy' }).getAttribute('href')
    ).toBe(
      '/org-acme/installs/install-acme/components/cmp-database/deploys/dpl-upstream'
    )
    expect(screen.queryByText('secret-old')).toBeNull()
    expect(screen.queryByText('secret-new')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: /next/i }))
    await screen.findByText('last_entry')
    expect(requests[1]).toEndWith('offset=20&limit=20')
    fireEvent.click(screen.getByRole('button', { name: 'Close panel' }))
    await waitFor(() =>
      expect(!!screen.queryByTestId('drift-changes-panel')).toBe(false)
    )
    await client.invalidateQueries({ queryKey: ['install-resource-changes'] })
    expect(requests).toHaveLength(2)
  } finally {
    view.unmount()
    client.clear()
    fetch.mockRestore()
  }
})
