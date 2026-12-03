import { expect, test } from 'bun:test'
import { stepsForRole } from './tour-schema'
import { validateTour, validateTourJSON } from './validate-tour'
import appBranches from './tours/app-branches.json'
import dashboardIntro from './tours/dashboard-intro.json'
import groupApprovals from './tours/group-approvals.json'

test.each([
  ['dashboard-intro', dashboardIntro],
  ['app-branches', appBranches],
  ['group-approvals', groupApprovals],
])('%s is a valid tour with known anchors', (_name, json) => {
  expect(validateTour(json).errors).toStrictEqual([])
})

test('unknown anchors are reported with the step path', () => {
  const { errors } = validateTour({
    ...dashboardIntro,
    steps: [{ target: 'main-nav.nope', title: 'Nope', body: 'Missing' }],
  })
  expect(errors).toStrictEqual([
    'steps.0.target: Unknown anchor "main-nav.nope"',
  ])
})

test('schema errors include the field path', () => {
  const { errors } = validateTour({ ...dashboardIntro, steps: [{ title: '' }] })
  expect(errors.some((e) => e.startsWith('steps.0.title'))).toBe(true)
  expect(errors.some((e) => e.startsWith('steps.0.body'))).toBe(true)
})

test('expiry must come after publish date', () => {
  const { errors } = validateTour({
    ...groupApprovals,
    expiresAt: groupApprovals.publishedAt,
  })
  expect(errors).toStrictEqual([
    'expiresAt: expiresAt must be after publishedAt',
  ])
})

test('trigger.after must name a journey', () => {
  const { errors } = validateTour({
    ...dashboardIntro,
    trigger: { route: '/:orgId', after: 'first_run' },
  })
  expect(errors[0]).toStartWith('trigger.after:')
})

test('invalid JSON is reported instead of throwing', () => {
  expect(validateTourJSON('{ nope').errors).toHaveLength(1)
})

test('role-specific steps only show for those roles', () => {
  const tour = validateTour(dashboardIntro).tour
  const titles = (role: Parameters<typeof stepsForRole>[1]) =>
    stepsForRole(tour, role).map((s) => s.title)
  expect(titles('org_admin')).toContain('Invite your team')
  expect(titles('org_read_only')).not.toContain('Invite your team')
})

test('a tour limited to an audience has no steps for other roles', () => {
  const tour = validateTour({
    ...appBranches,
    audience: { roles: ['org_admin'] },
  }).tour
  expect(stepsForRole(tour, 'org_admin').length).toBeGreaterThan(0)
  expect(stepsForRole(tour, 'org_read_only')).toStrictEqual([])
})
