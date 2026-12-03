import { expect, test } from 'bun:test'
import {
  autoStartEligibility,
  canSeeTour,
  nextAutoStartTour,
  type TTourContext,
  type TTourUser,
} from './tour-eligibility'
import { tourById } from '@/content/tours'

const dashboardIntro = tourById('dashboard-intro')
const appBranches = tourById('app-branches')
const groupApprovals = tourById('group-approvals')

const newUser: TTourUser = {
  role: 'org_admin',
  accountCreatedAt: '2026-12-02T10:00:00Z',
  completedJourneys: { first_run: '2026-12-02T11:00:00Z' },
  flags: ['group-approvals'],
}

const longTimeUser: TTourUser = {
  ...newUser,
  accountCreatedAt: '2025-03-10T10:00:00Z',
  completedJourneys: { first_run: '2025-03-11T10:00:00Z' },
}

const context = (overrides: Partial<TTourContext> = {}): TTourContext => ({
  user: newUser,
  progress: {},
  now: new Date('2026-12-03T12:00:00Z'),
  autoStartedThisSession: false,
  ...overrides,
})

test('a new account that finished onboarding gets the intro tour', () => {
  expect(autoStartEligibility(dashboardIntro, context())).toStrictEqual({
    eligible: true,
  })
})

test('intro waits until the first_run journey is complete', () => {
  const result = autoStartEligibility(
    dashboardIntro,
    context({ user: { ...newUser, completedJourneys: {} } })
  )
  expect(result).toStrictEqual({
    eligible: false,
    reason: 'Waiting for the first_run journey to finish',
  })
})

test('long-time accounts never auto-start intro tours', () => {
  const result = autoStartEligibility(
    dashboardIntro,
    context({ user: longTimeUser })
  )
  expect(result).toStrictEqual({
    eligible: false,
    reason: 'Account predates this tour',
  })
})

test('an old account that finishes onboarding after launch still gets the intro', () => {
  const user = {
    ...longTimeUser,
    completedJourneys: { first_run: '2026-12-02T09:00:00Z' },
  }
  expect(autoStartEligibility(dashboardIntro, context({ user })).eligible).toBe(
    true
  )
})

test('long-time accounts do get feature tours', () => {
  expect(
    autoStartEligibility(groupApprovals, context({ user: longTimeUser }))
      .eligible
  ).toBe(true)
})

test('a seen version does not auto-start again, a new version does', () => {
  const progress = {
    'dashboard-intro': { version: 1, status: 'dismissed' as const },
  }
  expect(
    autoStartEligibility(dashboardIntro, context({ progress }))
  ).toStrictEqual({ eligible: false, reason: 'Already seen this version' })
  expect(
    autoStartEligibility(
      { ...dashboardIntro, version: 2 },
      context({ progress })
    ).eligible
  ).toBe(true)
})

test('only one tour auto-starts per session', () => {
  expect(
    autoStartEligibility(
      dashboardIntro,
      context({ autoStartedThisSession: true })
    )
  ).toStrictEqual({
    eligible: false,
    reason: 'Another tour already ran this session',
  })
})

test('feature tours respect flags, publish dates, and expiry', () => {
  expect(
    autoStartEligibility(
      groupApprovals,
      context({ user: { ...newUser, flags: [] } })
    )
  ).toStrictEqual({
    eligible: false,
    reason: 'Feature flag "group-approvals" is off',
  })
  expect(
    autoStartEligibility(
      groupApprovals,
      context({ now: new Date('2026-11-30T12:00:00Z') })
    )
  ).toStrictEqual({ eligible: false, reason: 'Not published until 2026-12-01' })
  expect(
    autoStartEligibility(
      groupApprovals,
      context({ now: new Date('2027-03-01T12:00:00Z') })
    )
  ).toStrictEqual({ eligible: false, reason: 'Expired on 2027-03-01' })
})

test('roles outside the audience never see the tour', () => {
  const viewer = { ...newUser, role: 'org_read_only' as const }
  expect(canSeeTour(groupApprovals, viewer)).toBe(false)
  expect(
    autoStartEligibility(groupApprovals, context({ user: viewer }))
  ).toStrictEqual({ eligible: false, reason: 'No steps for this role' })
})

test('intro tours win over feature tours on the same page', () => {
  expect(nextAutoStartTour([groupApprovals, appBranches], context())?.id).toBe(
    'app-branches'
  )
  expect(
    nextAutoStartTour(
      [groupApprovals, appBranches],
      context({ user: longTimeUser })
    )?.id
  ).toBe('group-approvals')
})
