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
import { CycleChanges } from './CyclePanel'
import {
  changeKinds,
  changeTitle,
  cycleOutputDiff,
  cycleTrigger,
} from './history-changes'
import { InstallReconcile } from './InstallReconcile'
import { FreezeList } from './ReconcileFreezes'
import { mergeHistory } from './merge-history'
import { reconcileScope } from './reconcile-utils'

afterEach(cleanup)

test('cycle output diffs distinguish null from missing and omit protected values', () => {
  const paths = [
    'components.db.outputs.host',
    'components.api.outputs.host',
    'token',
    'unknown',
  ]
  expect(
    cycleOutputDiff(paths, {
      [paths[0]]: {
        old_present: true,
        old: null,
        new_present: false,
        masked: false,
      },
      [paths[1]]: {
        old_present: false,
        new_present: true,
        new: 'new.example.com',
        masked: false,
      },
      token: {
        old_present: true,
        old: 'hidden',
        new_present: false,
        masked: true,
      },
    })
  ).toEqual({
    before: 'db.host = null',
    after: 'api.host = "new.example.com"',
    namesOnly: ['token', 'unknown'],
  })
})

test('history advances the newer cursor before showing older events from either source', () => {
  const event = (day: number) => ({
    id: String(day),
    created_at: `2026-12-0${day}T00:00:00Z`,
  })
  const workflow = (day: number) => ({
    ...event(day),
    title: 'Provision',
    type: 'provision' as const,
    status: 'success' as const,
    steps: [],
  })
  const cycles = [{ runs: [event(8), event(6)], next: '6' }]
  const workflows = [
    {
      deployments: [workflow(7), workflow(3)],
      next_cursor: '3',
      limit: 2,
      page: 1,
      offset: 0,
      has_more: true,
    },
  ]
  const first = mergeHistory(cycles, workflows)
  expect(first.events.map((item) => item.id)).toEqual(['8', '7', '6'])
  expect(first.next).toBe('cycles')
  const more = [...cycles, { runs: [event(5), event(1)] }]
  const second = mergeHistory(more, workflows)
  expect(second.events.map((item) => item.id)).toEqual([
    '8',
    '7',
    '6',
    '5',
    '3',
  ])
  expect(second.next).toBe('workflows')
  const last = mergeHistory(more, [
    ...workflows,
    {
      ...workflows[0],
      deployments: [workflow(2)],
      next_cursor: undefined,
      has_more: false,
    },
  ])
  expect(last.events.map((item) => item.id)).toEqual([
    '8',
    '7',
    '6',
    '5',
    '3',
    '2',
    '1',
  ])
  expect(mergeHistory(cycles, workflows, 'workflow').events).toEqual(
    workflows[0].deployments
  )
})

test('a manual cycle separates the reason it started from the changes it found', () => {
  const run = {
    start_reason: 'operator-request',
    change_summary: {
      causes: ['inputs-change', 'template-change', 'upstream-output-change'],
    },
    incoming: [{ kind: 'inputs', id: 'later' }],
    evidence: {
      resources: [
        {
          resource_id: 'api',
          input_names: ['replicas'],
          output_names: ['db.host'],
          output_deploy_ids: { 'db.host': 'deploy-db' },
        },
        {
          resource_id: 'worker',
          causes: ['template-change'],
          expected_build_id: 'build-worker',
        },
      ],
    },
  }
  expect(cycleTrigger(run)).toBe('Manual request')
  render(
    <MemoryRouter>
      <SurfacesProvider>
        <CycleChanges run={run} />
      </SurfacesProvider>
    </MemoryRouter>
  )
  const inputs = within(screen.getByRole('region', { name: 'Input changes' }))
  expect(inputs.getByText('replicas')).toBeTruthy()
  expect(inputs.queryByText('later')).toBeNull()
  const outputs = within(screen.getByRole('region', { name: 'Output changes' }))
  expect(outputs.getByText('db.host')).toBeTruthy()
  expect(outputs.getByText('deploy-db')).toBeTruthy()
  expect(outputs.queryByText('worker')).toBeNull()
  expect(
    within(screen.getByRole('region', { name: 'Template changes' })).getByText(
      'build-worker'
    )
  ).toBeTruthy()
})

test('history identifies merged changes without treating later edits as causes', () => {
  const run = {
    start_reason: 'merged-follow-up',
    branch_run: { message: 'Update workers\n\nMore details' },
    change_summary: {
      source_counts: { 'app-config-version': 1, inputs: 2 },
      causes: ['inputs-change', 'template-change', 'upstream-output-change'],
      output_names: ['db.host'],
    },
    incoming: [{ kind: 'drift-step', id: 'later' }],
  }
  expect(changeTitle(run)).toBe('Update workers')
  expect([...changeKinds(run)].sort()).toEqual([
    'inputs-change',
    'template-change',
    'upstream-output-change',
  ])
  expect(changeKinds(run).has('state-drift')).toBe(false)
})

test('a pinned commit alone is not a trigger, including on legacy cycles', () => {
  const branch_run = { message: 'Unrelated commit' }
  expect(changeTitle({ branch_run, stage: 2, trigger: 'manual' })).toBe(
    'Stages 2 onward'
  )
  expect(
    changeTitle({ branch_run, change_summary: { causes: ['state-drift'] } })
  ).toBe('State drift detected')
  expect(
    changeTitle({ branch_run, change_summary: { causes: ['inputs-change'] } })
  ).toBe('Inputs changed')
})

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
      <SurfacesProvider>
        <InstallReconcile data={data} onReconcile={() => {}} {...handlers} />
      </SurfacesProvider>
    </MemoryRouter>
  )

const stage = (label: string) => screen.getByRole('region', { name: label })

const row = (id: string) =>
  document.querySelector(`[data-resource-id="${id}"]`) as HTMLElement

test('freeze previews transitive dependents and warns about active work', async () => {
  const submitted: unknown[] = []
  renderPage(
    {
      mode: 'manual',
      latest_run: { active: true },
      resources: resources.map((r) =>
        r.id === 'db' ? { ...r, dependent_ids: ['api', 'web'] } : r
      ),
    },
    {
      onFreeze: async (body) => {
        submitted.push(body)
      },
    }
  )
  fireEvent.click(screen.getByRole('button', { name: 'Freeze for database' }))
  await screen.findByText(/This change takes effect next cycle/)
  fireEvent.click(screen.getByText('Dependents only'))
  expect(screen.getByText('api, web')).toBeTruthy()
  fireEvent.click(screen.getByText('This resource and all dependents'))
  expect(screen.getByText('database, api, web')).toBeTruthy()
  fireEvent.click(screen.getByText('Save freeze'))
  await waitFor(() =>
    expect(submitted).toEqual([
      { resource_id: 'db', scope: 'both', reason: '', reminder: '' },
    ])
  )
})

test('a reminder survives changing from a fixed end time to a duration', async () => {
  const submitted: unknown[] = []
  renderPage(
    { mode: 'continuous', resources },
    {
      onFreeze: async (body) => {
        submitted.push(body)
      },
    }
  )
  fireEvent.click(screen.getByRole('button', { name: 'Freeze for database' }))
  fireEvent.change(await screen.findByLabelText('Reminder date (optional)'), {
    target: { value: '2032-01-02' },
  })
  fireEvent.click(screen.getByText('At a specific time'))
  fireEvent.change(screen.getByLabelText('Expiration date and time (UTC)'), {
    target: { value: '2020-01-02T10:00' },
  })
  expect(await screen.findByText(/Choose a future date/)).toBeTruthy()
  fireEvent.click(screen.getByText('After a duration'))
  fireEvent.change(screen.getByLabelText('Duration in minutes'), {
    target: { value: '90' },
  })
  expect(screen.getByText(/may deploy pending changes/)).toBeTruthy()
  fireEvent.click(screen.getByText('Save freeze'))
  await waitFor(() =>
    expect(submitted).toEqual([
      {
        resource_id: 'db',
        scope: 'resource',
        reason: '',
        reminder: '2032-01-02',
        duration_minutes: 90,
      },
    ])
  )
})

test('editing a freeze previews releases and saves against the viewed revision', async () => {
  const submitted: unknown[] = []
  renderPage(
    {
      mode: 'continuous',
      resources: resources.map((r) => ({
        ...r,
        dependent_ids: r.id === 'db' ? ['api', 'web'] : [],
        frozen_by:
          r.id === 'web' ? ['db', 'web'] : r.kind === 'sandbox' ? [] : ['db'],
      })),
      freezes: [
        {
          resource_id: 'db',
          id: 'f1',
          scope: 'both',
          reason: 'Migration',
          expires_at: '2099-01-02T10:15:31.123Z',
          revisions: [{}, {}],
        },
      ],
    },
    {
      onFreeze: async (body) => {
        submitted.push(body)
      },
    }
  )
  fireEvent.click(
    screen.getByRole('button', { name: 'Manage freeze for database' })
  )
  expect(await screen.findByLabelText('Reason (optional)')).toHaveValue(
    'Migration'
  )
  expect(screen.getByLabelText('Reminder date (optional)')).toBeTruthy()
  fireEvent.click(screen.getByText('This resource only'))
  expect(screen.getByText('Released after saving: api.')).toBeTruthy()
  expect(screen.getByText(/Also frozen by other holds: web/)).toBeTruthy()
  fireEvent.click(screen.getByText('Save changes'))
  await waitFor(() =>
    expect(submitted).toEqual([
      {
        resource_id: 'db',
        scope: 'resource',
        freeze_id: 'f1',
        expected_edits: 1,
        reason: 'Migration',
        expires_at: '2099-01-02T10:15:31.123Z',
        reminder: '',
      },
    ])
  )
})

test('stack release preserves independent holds and requires confirmation', async () => {
  const submitted: unknown[] = []
  const held = resources.map((r) => ({
    ...r,
    frozen_by: r.id === 'db' ? ['stack', 'db'] : ['stack'],
  }))
  renderPage(
    {
      mode: 'continuous',
      stack: { kind: 'stack', id: 'stack', name: 'stack' },
      resources: held,
      freezes: [
        { resource_id: 'stack', scope: 'dependents', id: 'f1' },
        { resource_id: 'db', id: 'f2', scope: 'resource' },
      ],
    },
    {
      onFreeze: async (body) => {
        submitted.push(body)
      },
    }
  )
  expect(reconcileScope(held, 1)).toEqual([])
  fireEvent.click(
    screen.getByRole('button', { name: 'Manage freeze for stack' })
  )
  fireEvent.click(await screen.findByText('Unfreeze'))
  await screen.findByText(/Also frozen by other holds: database/)
  expect(screen.getByText('sandbox, api, web')).toBeTruthy()
  expect(submitted).toHaveLength(0)
  fireEvent.click(screen.getByText('Remove freeze'))
  await waitFor(() =>
    expect(submitted).toEqual([
      {
        resource_id: 'stack',
        scope: 'release',
        freeze_id: 'f1',
        expected_edits: 0,
      },
    ])
  )
})

test('released freezes retain the original resource and revisions without live controls', async () => {
  render(
    <MemoryRouter>
      <SurfacesProvider>
        <FreezeList
          released
          onFilter={() => {}}
          onFreeze={async () => {}}
          data={{ resources: [] }}
          past={[
            {
              id: 'f2',
              resource_id: 'api',
              resource_name: 'api',
              expired: true,
              released_at: '2026-12-13T10:00:00Z',
            },
            {
              id: 'f1',
              resource_id: 'db',
              resource_name: 'database',
              released_by_id: 'sam',
              released_at: '2026-12-12T10:00:00Z',
              revisions: [
                {
                  actor_id: 'alex',
                  at: '2026-12-10T10:00:00Z',
                  scope: 'resource',
                  reason: 'Initial migration',
                },
                {
                  actor_id: 'sam',
                  at: '2026-12-11T10:00:00Z',
                  scope: 'both',
                  reason: 'Longer downtime',
                },
              ],
            },
          ]}
        />
      </SurfacesProvider>
    </MemoryRouter>
  )
  expect(screen.getByText(/Expired automatically/)).toBeTruthy()
  fireEvent.click(screen.getByRole('button', { name: 'History for database' }))
  expect(
    await screen.findByText(/Resource only · Initial migration/)
  ).toBeTruthy()
  expect(
    screen.getByText(/Resource and dependents · Longer downtime/)
  ).toBeTruthy()
  expect(screen.queryByRole('button', { name: /Manage freeze/ })).toBeNull()
})

test('Live follows the blocker and keeps incoming changes separate', () => {
  const failed = resource({
    ...resources[1],
    phase: 'failed',
    phase_step_id: 'step-1',
  })
  let opened: TInstallReconcileResource | undefined
  renderPage(
    {
      mode: 'continuous',
      inputs_id: 'new',
      pending_changes: true,
      latest_run: { active: true, inputs_id: 'pinned', follow_up: true },
      resources: [resources[0], { ...resources[3], phase: 'pending' }, failed],
    },
    {
      live: true,
      onOpenStep: (r) => {
        opened = r
      },
    }
  )
  expect(screen.queryByText('sandbox')).toBeNull()
  expect(
    screen.getByText('Changes saved since this reconcile started')
  ).toBeTruthy()
  expect(screen.getByText(/checks for remaining changes/)).toBeTruthy()
  fireEvent.click(screen.getByRole('button', { name: 'View failure' }))
  expect(opened).toBe(failed)
})

test('Live shows saved changes even without a new config or a requested follow-up', () => {
  renderPage(
    {
      mode: 'continuous',
      pending_changes: true,
      latest_run: { active: true, incoming: [{ kind: 'inputs', id: 'later' }] },
      resources,
    },
    { live: true }
  )
  expect(screen.getByText(/No automatic follow-up/)).toBeTruthy()
  expect(screen.queryByText(/checks for remaining changes/)).toBeNull()
})

test('Live opens the current workflow and keeps earlier workflows read-only', () => {
  renderPage(
    {
      latest_run: {
        active: true,
        status: 'failed-pending-retry',
        workflow_id: 'new',
        workflows: [
          { workflow_id: 'old', sequence: 1, status: 'cancelled' },
          { workflow_id: 'new', sequence: 2, status: 'failed-pending-retry' },
        ],
      },
      resources,
    },
    {
      live: true,
      renderWorkflow: (id, active) => (
        <span>
          {id}:{active ? 'active' : 'read-only'}
        </span>
      ),
    }
  )
  expect(screen.getByText('new:active')).toBeTruthy()
  expect(screen.getAllByText('Awaiting retry').length).toBeGreaterThan(0)
  const old = screen.getByRole('button', { name: /Attempt 1/ })
  expect(old.getAttribute('aria-expanded')).toBe('false')
  fireEvent.click(old)
  expect(screen.getByText('old:read-only')).toBeTruthy()
  expect(screen.queryByRole('table')).toBeNull()
})

test('Live does not offer recovery on a finished reconcile', () => {
  renderPage(
    {
      latest_run: { active: false, status: 'error' },
      resources: [{ ...resources[1], phase: 'failed' }],
    },
    { live: true }
  )
  expect(screen.getByText('No active reconcile')).toBeTruthy()
  expect(screen.queryByText('View failure')).toBeNull()
})

test('scope from a stage includes later drifted resources only', () => {
  expect(reconcileScope(resources, 1).map((r) => r.id)).toEqual(['db', 'web'])
  expect(reconcileScope(resources, 3).map((r) => r.id)).toEqual(['web'])
})

test('the first stack template is setup, not an update', () => {
  const stack = resource({ kind: 'stack', category: 'changes-not-applied' })
  renderPage({ stack, resources: [] })
  expect(screen.getByText('Pending setup')).toBeTruthy()
  cleanup()
  renderPage({
    stack: { ...stack, applied_config_id: 'previous' },
    resources: [],
  })
  expect(screen.getByText('Template update needed')).toBeTruthy()
})

test('an idle install shows stack alignment in Status without a cycle', () => {
  renderPage({
    stack: { id: 'stack', kind: 'stack', category: 'in-sync' },
    resources: [],
  })
  expect(screen.getByText('Status')).toBeTruthy()
  expect(screen.getByText('—')).toBeTruthy()
  expect(screen.getByText('In sync')).toBeTruthy()
})

test('a pending customer stack neither blocks nor joins a continuous reconcile', () => {
  const stack = resource({
    id: 'stack',
    name: 'stack',
    kind: 'stack',
    category: 'changes-not-applied',
    stack: { desired_version_status: 'awaiting-user-run' },
  })
  renderPage({ mode: 'continuous', stack, resources })
  expect(screen.getByText('Awaiting customer')).toBeTruthy()
  expect(screen.getByText('2 to reconcile · 1 customer action')).toBeTruthy()
  expect(screen.getAllByTestId('reconcile-stage')).toHaveLength(4)
  fireEvent.click(screen.getByRole('button', { name: 'Reconcile all' }))
  expect(screen.getAllByTestId('reconcile-review-resource')).toHaveLength(2)
  expect(
    screen.queryByRole('button', { name: 'View attempts for stack' })
  ).toBeNull()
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

test('images and actions filter through the type checkbox dropdown', () => {
  const withExtras = [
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
  renderPage({ resources: withExtras })

  expect(within(row('img')).getByText('In sync')).toBeTruthy()
  expect(within(row('act')).getByText('Changes not applied')).toBeTruthy()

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

  fireEvent.click(
    document.getElementById('dropdown-button-reconcile-resource-type')!
  )
  fireEvent.click(
    document.querySelector(
      'input[name="reconcile-resource-type-image"]'
    ) as HTMLInputElement
  )
  expect(within(row('img')).getByText('In sync')).toBeTruthy()
  expect(document.querySelector('[data-resource-id="act"]')).toBeNull()
  expect(document.querySelector('[data-resource-id="api"]')).toBeNull()
  expect(
    within(stage('Stage 3')).getByText(
      '1 more hidden by the filters above. They still reconcile.'
    )
  ).toBeTruthy()

  fireEvent.click(
    document.querySelector(
      'input[name="reconcile-resource-type-action"]'
    ) as HTMLInputElement
  )
  expect(within(row('img')).getByText('In sync')).toBeTruthy()
  expect(within(row('act')).getByText('Changes not applied')).toBeTruthy()
  expect(document.querySelector('[data-resource-id="api"]')).toBeNull()
  expect(
    within(stage('Stage 3')).getByText(
      '1 more hidden by the filters above. They still reconcile.'
    )
  ).toBeTruthy()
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
      "1 deployed resource isn't in the target run. Reconcile leaves it as it is."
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

  const offView = renderPage({ mode: 'off', resources })
  expect(within(offView.container).getByText('Off')).toBeTruthy()
  expect(
    within(offView.container).queryByRole('button', {
      name: /(?:Enter|Enable) reconcile mode/i,
    })
  ).toBeNull()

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
  expect(within(continuousView.container).getByText('Continuous')).toBeTruthy()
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
    screen.getByRole('button', { name: 'Cancel 2 runs and start continuous' })
  )
  await waitFor(() => expect(submitted).toEqual([['continuous', true]]))
})
