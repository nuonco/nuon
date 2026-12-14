import { afterEach, expect, test } from 'bun:test'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import type { TInstallReconcile, TInstallReconcileResource } from '@/types'
import { InstallReconcile } from './InstallReconcile'
import { reconcileScope } from './reconcile-utils'

afterEach(cleanup)

const resource = (
  overrides: TInstallReconcileResource
): TInstallReconcileResource => ({
  kind: 'component',
  category: 'in-sync',
  needs_reconcile: false,
  ...overrides,
})

const resources = [
  resource({ id: 'sbx', name: 'sandbox', kind: 'sandbox', stage: 1 }),
  resource({
    id: 'db',
    name: 'database',
    stage: 2,
    category: 'changes-not-applied',
    needs_reconcile: true,
  }),
  resource({ id: 'api', name: 'api', stage: 3 }),
  resource({
    id: 'web',
    name: 'web',
    stage: 4,
    category: 'state-drift-detected',
    needs_reconcile: true,
  }),
]

const renderPage = (
  data: TInstallReconcile,
  handlers: Partial<Parameters<typeof InstallReconcile>[0]> = {}
) =>
  render(
    <MemoryRouter>
      <InstallReconcile data={data} onReconcile={() => {}} {...handlers} />
    </MemoryRouter>
  )

const stage = (label: string) => screen.getByRole('region', { name: label })

const row = (id: string) =>
  document.querySelector(`[data-resource-id="${id}"]`) as HTMLElement

test('scope from a stage includes later drifted resources only', () => {
  expect(reconcileScope(resources, 1).map((r) => r.id)).toEqual(['db', 'web'])
  expect(reconcileScope(resources, 3).map((r) => r.id)).toEqual(['web'])
})

test('reconcile buttons start from the chosen stage and disable when nothing is left', () => {
  const started: number[] = []
  renderPage({ resources }, { onReconcile: (s) => started.push(s) })

  fireEvent.click(
    within(stage('Stage 1 · Sandbox')).getByRole('button', {
      name: 'Reconcile all',
    })
  )
  fireEvent.click(
    within(stage('Stage 3')).getByRole('button', {
      name: 'Reconcile from here',
    })
  )
  expect(started).toEqual([1, 3])

  const done = renderPage({
    resources: resources.map((r) => ({
      ...r,
      needs_reconcile: r.id !== 'web',
    })),
  })
  expect(
    within(done.container)
      .getAllByRole('button', { name: 'Reconcile from here' })
      .at(-1)
  ).toHaveAttribute('aria-disabled', 'true')
})

test('view changes shows only on drifted rows', () => {
  const viewed: string[] = []
  renderPage({ resources }, { onViewChanges: (r) => viewed.push(r.id!) })

  expect(
    within(row('sbx')).queryByRole('button', { name: 'View changes' })
  ).toBeNull()
  expect(
    within(row('api')).queryByRole('button', { name: 'View changes' })
  ).toBeNull()
  fireEvent.click(
    within(row('web')).getByRole('button', { name: 'View changes' })
  )
  expect(viewed).toEqual(['web'])
})

test('an active run disables starting another and opens failed or approval steps', () => {
  const opened: string[] = []
  renderPage(
    {
      latest_run: { active: true, status: 'in-progress', workflow_id: 'wf1' },
      resources: resources.map((r) =>
        r.id === 'db'
          ? { ...r, phase: 'awaiting-approval', phase_step_id: 'step-db' }
          : r.id === 'web'
            ? { ...r, phase: 'failed', phase_step_id: 'step-web' }
            : { ...r, phase: 'skipped' }
      ),
    },
    {
      onOpenStep: (r) => opened.push(r.phase_step_id!),
      deploymentHref: '/wf1',
      cancelAction: <button type="button">Cancel reconcile</button>,
    }
  )

  for (const button of screen.getAllByRole('button', {
    name: /Reconcile (all|from here)/,
  })) {
    expect(button).toHaveAttribute('aria-disabled', 'true')
  }
  expect(within(row('sbx')).getByText('Skipped, already in sync')).toBeTruthy()
  fireEvent.click(
    within(row('db')).getByRole('button', { name: 'Review plan' })
  )
  fireEvent.click(
    within(row('web')).getByRole('button', { name: 'View failure' })
  )
  expect(opened).toEqual(['step-db', 'step-web'])
  expect(screen.getByRole('button', { name: 'Cancel reconcile' })).toBeTruthy()
  expect(screen.getByRole('link', { name: 'View deployment' })).toBeTruthy()
})
