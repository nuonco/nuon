import { afterEach, expect, test } from 'bun:test'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { SurfacesProvider } from '@/providers/surfaces-provider'
import type { TInstallReconcile, TInstallReconcileResource } from '@/types'
import { EnterReconcileModeModal } from './EnterReconcileModeModal'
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
    drift_causes: ['template-change'],
  }),
  resource({ id: 'api', name: 'api', stage: 3 }),
  resource({
    id: 'web',
    name: 'web',
    stage: 4,
    category: 'state-drift-detected',
    needs_reconcile: true,
    drift_causes: ['state-drift', 'inputs-change', 'upstream-output-change'],
    hooks: [{ name: 'smoke-test', trigger: 'post-deploy-component' }],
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

test('selecting a stage highlights its scope inline and requires confirmation for later stages', async () => {
  const started: { stage: number; approveAll: boolean }[] = []
  renderPage(
    { resources },
    {
      onReconcile: (s, values, onSuccess) => {
        started.push({ stage: s, approveAll: values.approveAll })
        onSuccess()
      },
    }
  )

  // Stage 1 opens directly to the inline step review and highlights every stage.
  fireEvent.click(
    within(stage('Stage 1 · Sandbox')).getByRole('button', {
      name: 'Reconcile all',
    })
  )
  expect(stage('Stage 1 · Sandbox')).toHaveAttribute('data-in-scope', '')
  expect(stage('Stage 4')).toHaveAttribute('data-in-scope', '')
  const reviewRegion = () =>
    screen.getByRole('region', { name: 'Reconciliation review' })
  expect(
    within(reviewRegion()).getByText('Reconcile · all stages')
  ).toBeTruthy()
  expect(
    within(reviewRegion()).getAllByTestId('reconcile-review-resource')
  ).toHaveLength(2)

  // Stage 3 highlights stages 3–4 (leaving 1–2 outside scope) and asks to confirm partial scope first.
  fireEvent.click(
    within(stage('Stage 3')).getByRole('button', {
      name: 'Reconcile stage 3',
    })
  )
  expect(stage('Stage 1 · Sandbox')).not.toHaveAttribute('data-in-scope')
  expect(stage('Stage 2')).not.toHaveAttribute('data-in-scope')
  expect(stage('Stage 3')).toHaveAttribute('data-in-scope', '')
  expect(stage('Stage 4')).toHaveAttribute('data-in-scope', '')
  expect(
    within(reviewRegion()).getByText('Reconcile from stage 3?')
  ).toBeTruthy()

  fireEvent.click(
    within(reviewRegion()).getByRole('button', { name: 'Review scope' })
  )
  expect(
    within(reviewRegion()).getByText('Reconcile · stages 3–4')
  ).toBeTruthy()

  fireEvent.click(
    within(reviewRegion()).getByRole('checkbox', {
      name: /Approve all plans/,
    })
  )
  fireEvent.click(
    within(reviewRegion()).getByRole('button', { name: 'Start reconcile' })
  )
  await waitFor(() => expect(started).toEqual([{ stage: 3, approveAll: true }]))
  expect(
    screen.queryByRole('region', { name: 'Reconciliation review' })
  ).toBeNull()
})

test('stage buttons disable when nothing is left to reconcile from that stage onward', () => {
  const done = renderPage({
    resources: resources.map((r) => ({
      ...r,
      needs_reconcile: r.id !== 'web',
    })),
  })
  expect(
    within(done.container).getByRole('button', { name: 'Reconcile stage 4' })
  ).toHaveAttribute('aria-disabled', 'true')
})

test('images and actions hide behind the show filters but still count', () => {
  const hidden = [
    ...resources,
    resource({
      id: 'img',
      name: 'img_api',
      kind: 'image',
      component_type: 'external_image',
      stage: 3,
    }),
    resource({
      id: 'act',
      name: 'action_curl',
      kind: 'image',
      component_type: 'external_image',
      stage: 2,
      category: 'changes-not-applied',
      needs_reconcile: true,
    }),
  ]
  renderPage({ resources: hidden })

  expect(document.querySelector('[data-resource-id="img"]')).toBeNull()
  expect(document.querySelector('[data-resource-id="act"]')).toBeNull()

  expect(
    screen.getAllByText(
      '1 more hidden by the filters above. They still reconcile.'
    )
  ).toHaveLength(2)

  // Hidden drifted resources remain in the reconcile scope.
  fireEvent.click(
    within(stage('Stage 2')).getByRole('button', { name: 'Reconcile stage 2' })
  )
  expect(
    within(
      screen.getByRole('region', { name: 'Reconciliation review' })
    ).getByText(/action_curl/)
  ).toBeTruthy()
  fireEvent.click(
    screen.getByRole('button', { name: 'Close reconciliation review' })
  )

  fireEvent.click(screen.getByRole('checkbox', { name: 'Images (1)' }))
  expect(within(row('img')).getByText('In sync')).toBeTruthy()
  expect(
    screen.getAllByText(
      '1 more hidden by the filters above. They still reconcile.'
    )
  ).toHaveLength(1)

  fireEvent.click(screen.getByRole('checkbox', { name: 'Actions (1)' }))
  expect(within(row('act')).getByText('Changes not applied')).toBeTruthy()
  expect(screen.queryByText(/hidden by the filters/)).toBeNull()
})

test('disabled components are hidden from the reconcile view and omit empty stages', () => {
  renderPage({
    resources: [
      ...resources,
      resource({
        id: 'audit',
        name: 'audit_log_exporter',
        stage: 2,
        category: 'disabled',
        needs_reconcile: false,
      }),
      resource({
        id: 'legacy',
        name: 'legacy_only',
        stage: 5,
        category: 'disabled',
        needs_reconcile: false,
      }),
      resource({
        id: 'orphan',
        name: 'old_load_balancer',
        stage: 2,
        category: 'unknown',
        drift_causes: ['upstream-output-change'],
      }),
    ],
  })

  expect(document.querySelector('[data-resource-id="audit"]')).toBeNull()
  expect(document.querySelector('[data-resource-id="legacy"]')).toBeNull()
  expect(document.querySelector('[data-resource-id="orphan"]')).toBeNull()
  expect(screen.queryByRole('region', { name: 'Stage 5' })).toBeNull()
  expect(
    screen.getByText('4 of 4 resources · Filters only change visibility')
  ).toBeTruthy()
  expect(
    screen.getByText(
      "1 deployed resource isn't in this configuration. Reconcile leaves it as it is."
    )
  ).toBeTruthy()
})

test('search filters visible rows without changing reconcile scope', () => {
  renderPage({ resources })

  fireEvent.change(screen.getByRole('textbox', { name: 'Search resources' }), {
    target: { value: 'web' },
  })
  expect(document.querySelector('[data-resource-id="web"]')).toBeTruthy()
  expect(document.querySelector('[data-resource-id="db"]')).toBeNull()
  expect(
    screen.getByText('1 of 4 resources · Filters only change visibility')
  ).toBeTruthy()
})

test('drift tiles show up to two inline and collapse extras into +N', () => {
  renderPage({ resources })
  const webRow = row('web')
  expect(within(webRow).getByText('Inputs')).toBeTruthy()
  expect(within(webRow).getByText('Outputs')).toBeTruthy()
  expect(within(webRow).getByText('+1')).toBeTruthy()
})

test('view changes shows only on drifted rows', () => {
  const viewed: string[] = []
  renderPage({ resources }, { onViewChanges: (r) => viewed.push(r.id!) })

  expect(
    within(row('sbx')).queryByRole('button', { name: /View changes/ })
  ).toBeNull()
  expect(
    within(row('api')).queryByRole('button', { name: /View changes/ })
  ).toBeNull()
  fireEvent.click(
    within(row('web')).getByRole('button', { name: 'View changes for web' })
  )
  expect(viewed).toEqual(['web'])
})

test('the inputs slot opens the inputs panel and hides without a handler', () => {
  const opened: number[] = []
  renderPage(
    { inputs_id: 'inp456', resources },
    { onViewInputs: () => opened.push(1) }
  )
  expect(screen.queryByText('inp456')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'View inputs' }))
  expect(opened).toEqual([1])

  const noHandler = renderPage({ inputs_id: 'inp456', resources })
  expect(
    within(noHandler.container).queryByRole('button', { name: 'View inputs' })
  ).toBeNull()

  const noInputs = renderPage({ resources })
  expect(within(noInputs.container).getByText('None')).toBeTruthy()
})

test('an active run offers restart from a stage and opens failed or approval steps', () => {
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

  expect(
    screen.queryAllByRole('button', { name: /Reconcile (all|stage \d+)/ })
  ).toHaveLength(0)
  fireEvent.click(screen.getByRole('button', { name: 'Restart from stage 2' }))
  const review = screen.getByRole('region', { name: 'Reconciliation review' })
  expect(within(review).getByText('Restart from stage 2?')).toBeTruthy()
  fireEvent.click(
    within(review).getByRole('button', { name: 'Close reconciliation review' })
  )
  expect(within(row('sbx')).getAllByText('In sync')).toHaveLength(2)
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

test('a requested restart stays visible after the old run stops', () => {
  renderPage({
    resources,
    latest_run: {
      workflow_id: 'wf-old',
      status: 'cancelled',
      active: false,
      stage: 1,
      restart_stage: 3,
    },
  })

  expect(
    screen.getByText(
      'Restart requested. The current run stops after its active step group, then a new run starts from stage 3.'
    )
  ).toBeTruthy()
})

test('reconcile mode header switches between off, manual, continuous, and draining', () => {
  const actions: string[] = []

  const offView = renderPage(
    { mode: 'off', resources },
    { onEnterMode: () => actions.push('enter') }
  )
  expect(within(offView.container).getByText('Reconcile mode off')).toBeTruthy()
  fireEvent.click(
    within(offView.container).getByRole('button', {
      name: 'Enter Reconcile mode',
    })
  )
  expect(actions).toEqual(['enter'])

  const continuousView = renderPage(
    {
      mode: 'continuous',
      draining: true,
      resources: resources.map((r) =>
        r.id === 'db'
          ? {
              ...r,
              keeps_drifting: true,
              keeps_drifting_reason:
                'Reconciled for state drift 3 times in the last hour.',
            }
          : r
      ),
    },
    {
      onSwitchMode: (mode) => actions.push(`switch:${mode}`),
      onExitMode: () => actions.push('exit'),
      onForceCancelDrain: () => actions.push('force-cancel'),
    }
  )
  expect(
    within(continuousView.container).getByText('Reconcile mode · Continuous')
  ).toBeTruthy()
  expect(
    within(continuousView.container).getByText('Keeps drifting')
  ).toBeTruthy()
  for (const button of within(continuousView.container).getAllByRole('button', {
    name: /Reconcile (all|stage \d+)/,
  })) {
    expect(button).toHaveAttribute('aria-disabled', 'true')
  }
  fireEvent.click(
    within(continuousView.container).getByRole('button', {
      name: 'Force cancel runs',
    })
  )
  expect(actions).toContain('force-cancel')
})

test('EnterReconcileModeModal submits chosen mode and cancel flag', async () => {
  const submitted: Array<[string, boolean]> = []
  render(
    <MemoryRouter>
      <SurfacesProvider>
        <EnterReconcileModeModal
          isVisible
          onClose={() => {}}
          activeDeployments={[
            {
              workflow_id: 'wf-1',
              type: 'deploy_components',
              name: 'Deploy api',
              status: 'in-progress',
            },
            {
              workflow_id: 'wf-2',
              type: 'reprovision_sandbox',
              name: 'Reprovisioning sandbox',
              status: 'failed-pending-retry',
            },
          ]}
          onConfirm={(mode, cancelActive) =>
            submitted.push([mode, cancelActive])
          }
        />
      </SurfacesProvider>
    </MemoryRouter>
  )

  const running = screen.getByRole('list', { name: /^Running/ })
  const stopped = screen.getByRole('list', { name: /^Stopped after a failure/ })
  expect(within(running).getByText('Deploy api')).toBeTruthy()
  expect(within(running).queryByText('Reprovisioning sandbox')).toBeNull()
  expect(within(stopped).getByText('Reprovisioning sandbox')).toBeTruthy()
  expect(within(stopped).queryByText('Deploy api')).toBeNull()

  fireEvent.click(screen.getByRole('radio', { name: /Continuous/i }))
  fireEvent.click(
    screen.getByRole('button', { name: 'Cancel 2 runs and start Continuous' })
  )
  await waitFor(() => expect(submitted).toEqual([['continuous', true]]))
})
