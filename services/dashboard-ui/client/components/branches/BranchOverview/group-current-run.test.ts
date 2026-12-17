import { expect, test } from 'bun:test'
import type { TInstallWorkflow } from '@/types'
import { groupCurrentRuns } from './group-current-run'

const group = (...ids: (string | undefined)[]) => ({
  id: 'east',
  name: 'East',
  status: 'in-progress',
  installs: ids.map((appliedConfigId, i) => ({
    id: `${i}`,
    name: `install-${i}`,
    status: 'pending',
    appliedConfigId,
  })),
})

const run = (id: string, status: string): TInstallWorkflow =>
  ({
    id,
    status: { status },
    steps: [
      { name: 'plan install group: East', status: { status: 'approved' } },
    ],
    app_branch_runs: [
      { app_config_id: id, vcs_connection_commit: { message: `Deploy ${id}` } },
    ],
  }) as TInstallWorkflow

test('approval does not replace the applied run when deployment fails or is pending', () => {
  const runs = [run('c', 'pending'), run('b', 'error'), run('a', 'success')]
  expect(groupCurrentRuns([group('a', 'a')], runs, '/main').east).toMatchObject(
    {
      message: 'Deploy a',
      runHref: '/main/runs/a',
    }
  )
  expect(groupCurrentRuns([group('a', 'b')], runs, '/main').east).toBe('Mixed')
  expect(groupCurrentRuns([group('b', 'b')], runs, '/main').east).toMatchObject(
    {
      runHref: '/main/runs/b',
    }
  )
})

test('does not guess a run from incomplete membership or missing history', () => {
  const runs = [run('a', 'success')]
  for (const item of [
    group('a', undefined),
    group('old'),
    { ...group('a'), plannedCount: 2 },
  ]) {
    expect(groupCurrentRuns([item], runs, '/main').east).toBe('Unavailable')
  }
  expect(groupCurrentRuns([group()], runs, '/main').east).toBeUndefined()
})

test('ignores no-op runs and does not guess between matching deployments', () => {
  const rerun = run('b', 'success')
  const branchRun = rerun.app_branch_runs![0]
  branchRun.app_config_id = 'a'
  branchRun.no_config_changes = true
  const runs = [rerun, run('a', 'success')]
  expect(groupCurrentRuns([group('a')], runs, '/main').east).toMatchObject({
    runHref: '/main/runs/a',
  })
  branchRun.no_config_changes = false
  expect(groupCurrentRuns([group('a')], runs, '/main').east).toBe('Unavailable')
})
