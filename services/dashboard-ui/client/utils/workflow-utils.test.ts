import { describe, expect, test } from 'bun:test'
import {
  bypassedSkipsInGroup,
  getAccountDisplayName,
  getApprovalHref,
  getAutoApprovedBadge,
  getWorkflowBadge,
  getWorkflowHref,
  getStepBadge,
  getStepBadges,
  getStepButtons,
  getStepBanner,
  getWorkflowStepTitle,
  isRetryChain,
} from './workflow-utils'
import type { TWorkflow, TWorkflowStep, TWorkflowStepApproval } from '@/types'

describe('workflow-utils', () => {
  describe('getWorkflowStepTitle', () => {
    const eventWaitStep = (name?: string) =>
      ({ name, links: { event_wait: {} } }) as TWorkflowStep

    test('formats wait-for event names', () => {
      expect(getWorkflowStepTitle(eventWaitStep('wait_for_event'))).toBe(
        'Wait for event'
      )
      expect(getWorkflowStepTitle(eventWaitStep('wait-for-deploy'))).toBe(
        'Wait for deploy'
      )
    })

    test('does not treat prefixes of words as for', () => {
      expect(getWorkflowStepTitle(eventWaitStep('wait_forever'))).toBe(
        'Wait forever'
      )
      expect(getWorkflowStepTitle(eventWaitStep('wait-format'))).toBe(
        'Wait format'
      )
    })

    test('falls back when the wait-for remainder is empty', () => {
      expect(getWorkflowStepTitle(eventWaitStep('wait_for_'))).toBe(
        'Wait for event'
      )
    })

    test('uses sentence case for plain names', () => {
      expect(getWorkflowStepTitle(eventWaitStep('deploy application'))).toBe(
        'Deploy application'
      )
    })

    test('uses the dashboard label for the build step', () => {
      expect(
        getWorkflowStepTitle({
          name: 'building components and sandbox',
        })
      ).toBe('Build components and sandbox')
      expect(
        getWorkflowStepTitle({
          name: 'building components and sandbox (skipped)',
        })
      ).toBe('Build components and sandbox (skipped)')
    })

    test('handles undefined and empty names', () => {
      expect(getWorkflowStepTitle(eventWaitStep())).toBe('')
      expect(getWorkflowStepTitle(eventWaitStep(''))).toBe('')
      expect(getWorkflowStepTitle()).toBe('')
    })
  })

  describe('getWorkflowBadge', () => {
    test('should return correct badge for success workflow', () => {
      const workflow: TWorkflow = {
        status: {
          status: 'success',
        },
      } as TWorkflow

      const badge = getWorkflowBadge(workflow)
      expect(badge).toEqual({
        children: 'Completed',
        theme: 'success',
      })
    })

    test('should return correct badge for error workflow', () => {
      const workflow: TWorkflow = {
        status: {
          status: 'error',
        },
      } as TWorkflow

      const badge = getWorkflowBadge(workflow)
      expect(badge).toEqual({
        children: 'Failed',
        theme: 'error',
      })
    })

    test('should return correct badge for approval-awaiting workflow', () => {
      const workflow: TWorkflow = {
        status: {
          status: 'approval-awaiting',
        },
      } as TWorkflow

      const badge = getWorkflowBadge(workflow)
      expect(badge).toEqual({
        children: 'Awaiting approval',
        theme: 'warn',
      })
    })

    test('should return empty object for unknown workflow status', () => {
      const workflow: TWorkflow = {
        status: {
          status: 'unknown_status' as any,
        },
      } as TWorkflow

      const badge = getWorkflowBadge(workflow)
      expect(badge).toEqual({})
    })

    test('should return empty object for workflow without status', () => {
      const workflow: TWorkflow = {} as TWorkflow

      const badge = getWorkflowBadge(workflow)
      expect(badge).toEqual({})
    })
  })

  describe('getStepBadge', () => {
    test('should return retried badge when step is retried', () => {
      const step: TWorkflowStep = {
        retried: true,
      } as TWorkflowStep

      const badge = getStepBadge(step)
      expect(badge).toEqual({
        children: 'Retried',
        theme: 'info',
      })
    })

    test('should return skipped badge when execution_type is skipped', () => {
      const step: TWorkflowStep = {
        execution_type: 'skipped',
        retried: false,
      } as TWorkflowStep

      const badge = getStepBadge(step)
      expect(badge).toEqual({
        children: 'Skipped',
      })
    })

    test('should return correct badge for approved step', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'approved',
        },
        retried: false,
      } as TWorkflowStep

      const badge = getStepBadge(step)
      expect(badge).toEqual({
        children: 'Plan approved',
        theme: 'success',
      })
    })

    test('should return "Plan created" badge for approved step when planOnly', () => {
      const step: TWorkflowStep = {
        execution_type: 'approval',
        status: {
          status: 'approved',
        },
        retried: false,
      } as TWorkflowStep

      const badge = getStepBadge(step, false, true)
      expect(badge).toEqual({
        children: 'Plan created',
        theme: 'success',
      })
    })

    test('should return correct badge for approval-denied step', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'approval-denied',
        },
        retried: false,
      } as TWorkflowStep

      const badge = getStepBadge(step)
      expect(badge).toEqual({
        children: 'Plan denied',
        theme: 'neutral',
      })
    })

    test('should return awaiting approval badge for approval-awaiting step when not approval prompt', () => {
      const step: TWorkflowStep = {
        execution_type: 'approval',
        status: { status: 'approval-awaiting' },
        retried: false,
      } as TWorkflowStep

      const badge = getStepBadge(step, false)
      expect(badge).toEqual({
        children: 'Awaiting approval',
        theme: 'warn',
      })
    })

    test('should return awaiting approval badge for approval-awaiting step when approval prompt', () => {
      const step: TWorkflowStep = {
        execution_type: 'approval',
        status: { status: 'approval-awaiting' },
        retried: false,
      } as TWorkflowStep

      const badge = getStepBadge(step, true)
      expect(badge).toEqual({
        children: 'Awaiting approval',
        theme: 'warn',
      })
    })

    test('should return auto-approved badge for pending approval step', () => {
      const step: TWorkflowStep = {
        execution_type: 'approval',
        status: { status: 'pending' },
        retried: false,
      } as TWorkflowStep

      const badge = getStepBadge(step, false)
      expect(badge).toEqual({
        children: 'Auto approved',
        theme: 'info',
      })
    })

    test('should return policy auto-approved badge', () => {
      const step: TWorkflowStep = {
        execution_type: 'approval',
        status: {
          status: 'approved',
          metadata: {
            check: 'policy-auto-approve',
            auto_approved: true,
          },
        },
        retried: false,
      } as TWorkflowStep

      expect(getStepBadges(step, false)).toEqual([
        { children: 'Auto-approved (policies)', theme: 'info' },
        { children: 'Plan approved', theme: 'success' },
      ])
    })

    test('shows auto approved for an approved step answered by auto-approve', () => {
      const step = {
        execution_type: 'approval',
        status: { status: 'approved' },
        approval: { type: 'terraform_plan', response: { type: 'auto-approve' } },
        retried: false,
      } as TWorkflowStep

      expect(getStepBadges(step, false)).toEqual([
        { children: 'Auto approved', theme: 'info' },
        { children: 'Plan approved', theme: 'success' },
      ])
      expect(getStepBadges(step, false, true)).toEqual([
        { children: 'Plan created', theme: 'success' },
      ])
    })

    test('keeps the completed badge next to auto approved for approve-all', () => {
      const step = {
        execution_type: 'approval',
        status: { status: 'success' },
        approval: { type: 'approve-all' },
        retried: false,
      } as TWorkflowStep

      expect(getStepBadges(step, false)).toEqual([
        { children: 'Auto approved', theme: 'info' },
        { children: 'Completed', theme: 'success' },
      ])
    })

    test('keeps plan approved for a human approval', () => {
      const step = {
        execution_type: 'approval',
        status: { status: 'approved' },
        approval: { type: 'terraform_plan', response: { type: 'approve' } },
        retried: false,
      } as TWorkflowStep

      expect(getStepBadge(step, false).children).toBe('Plan approved')
      expect(getAutoApprovedBadge(step)).toBeUndefined()
    })

    test('only approval steps get an auto-approved badge', () => {
      expect(
        getAutoApprovedBadge({
          execution_type: 'system',
          approval: { response: { type: 'auto-approve' } },
        } as TWorkflowStep)
      ).toBeUndefined()
    })

    test('should return stale-plan badge for stale plan error', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'error',
          metadata: { check: 'stale-plan' },
        },
        retried: false,
      } as TWorkflowStep

      const badge = getStepBadge(step)
      expect(badge).toEqual({
        children: 'Plan stale',
        theme: 'warn',
      })
    })

    test('should return superseded badge for superseded plan error', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'error',
          metadata: { check: 'superseded' },
        },
        retried: false,
      } as TWorkflowStep

      const badge = getStepBadge(step)
      expect(badge).toEqual({
        children: 'Plan superseded',
        theme: 'warn',
      })
    })

    test('should return empty object for step without status', () => {
      const step: TWorkflowStep = {
        retried: false,
      } as TWorkflowStep

      const badge = getStepBadge(step)
      expect(badge).toEqual({})
    })
  })

  describe('getStepButtons', () => {
    test('should show approval and cancel buttons for approval-awaiting step', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'approval-awaiting',
        },
      } as TWorkflowStep

      const buttons = getStepButtons(step)
      expect(buttons).toEqual({
        approval: true,
        cancel: true,
        retry: false,
      })
    })

    test('should show retry button for error step with retryable flag', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'error',
        },
        retryable: true,
        retried: false,
      } as TWorkflowStep

      const buttons = getStepButtons(step)
      expect(buttons).toEqual({
        approval: false,
        cancel: false,
        retry: true,
      })
    })

    test('should not show retry button for error step without retryable flag', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'error',
        },
        retryable: false,
      } as TWorkflowStep

      const buttons = getStepButtons(step)
      expect(buttons).toEqual({
        approval: false,
        cancel: false,
        retry: false,
      })
    })

    test('should not show retry button for error step that was already retried', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'error',
        },
        retryable: true,
        retried: true,
      } as TWorkflowStep

      const buttons = getStepButtons(step)
      expect(buttons).toEqual({
        approval: false,
        cancel: false,
        retry: false,
      })
    })

    test('should show cancel button for in-progress step', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'in-progress',
        },
      } as TWorkflowStep

      const buttons = getStepButtons(step)
      expect(buttons).toEqual({
        approval: false,
        cancel: true,
        retry: false,
      })
    })

    test('should not show any buttons for success step', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'success',
        },
      } as TWorkflowStep

      const buttons = getStepButtons(step)
      expect(buttons).toEqual({
        approval: false,
        cancel: false,
        retry: false,
      })
    })

    test('should handle step without status', () => {
      const step: TWorkflowStep = {} as TWorkflowStep

      const buttons = getStepButtons(step)
      expect(buttons).toEqual({
        approval: false,
        cancel: false,
        retry: false,
      })
    })
  })

  describe('getStepBanner', () => {
    test('should return error banner for error step', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'error',
          status_human_description: 'Connection failed',
        },
      } as TWorkflowStep

      const banner = getStepBanner(step)
      expect(banner).toEqual({
        copy: 'Step encountered an error: Connection failed',
        theme: 'error',
        title: 'Step undefined failed',
      })
    })

    test('should return cancelled banner for cancelled step', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'cancelled',
          status_human_description: 'User cancelled',
        },
      } as TWorkflowStep

      const banner = getStepBanner(step)
      expect(banner).toEqual({
        copy: 'Step was cancelled: User cancelled',
        theme: 'neutral',
        title: 'Step undefined cancelled',
      })
    })

    test('should return discarded banner for discarded step', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'discarded',
          status_human_description: 'Step discarded',
        },
      } as TWorkflowStep

      const banner = getStepBanner(step)
      expect(banner).toEqual({
        copy: 'Step was discarded: Step discarded',
        theme: 'default',
        title: 'Step undefined discarded',
      })
    })

    test('should return user-skipped banner with email', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'user-skipped',
          status_human_description: 'Manually skipped',
        },
        created_by: {
          email: 'user@example.com',
        },
      } as TWorkflowStep

      const banner = getStepBanner(step)
      expect(banner).toEqual({
        copy: 'Step was skipped by user@example.com: Manually skipped',
        theme: 'default',
        title: 'Step undefined skipped',
      })
    })

    test('should return skipped banner for skipped execution type', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'success',
        },
        execution_type: 'skipped',
      } as TWorkflowStep

      const banner = getStepBanner(step)
      expect(banner).toEqual({
        copy: 'Step was skipped due to being a plan only workflow',
        theme: 'default',
        title: 'Step undefined skipped',
      })
    })

    test('should return retried banner for retried step', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'success',
          status_human_description: 'Completed after retry',
        },
        retryable: true,
        retried: true,
        created_by: {
          email: 'user@example.com',
        },
      } as TWorkflowStep

      const banner = getStepBanner(step)
      expect(banner).toEqual({
        copy: 'Step was retried by user@example.com: Completed after retry',
        theme: 'info',
        title: 'Step undefined retried',
      })
    })

    test('should return stale plan banner', () => {
      const step: TWorkflowStep = {
        name: 'approve plan',
        status: {
          status: 'error',
          metadata: {
            check: 'stale-plan',
            detail:
              'Approval was submitted 4380m after plan creation (threshold: 4320m)',
          },
        },
      } as TWorkflowStep

      const banner = getStepBanner(step)
      expect(banner).toEqual({
        copy: 'Approval was submitted 4380m after plan creation (threshold: 4320m)  The step will be automatically retried with a fresh plan.',
        theme: 'warn',
        title: 'Step approve plan — plan stale',
      })
    })

    test('should return superseded plan banner', () => {
      const step: TWorkflowStep = {
        name: 'approve plan',
        status: {
          status: 'error',
          metadata: {
            check: 'superseded',
            detail: 'A newer deploy was approved for this component',
          },
        },
      } as TWorkflowStep

      const banner = getStepBanner(step)
      expect(banner).toEqual({
        copy: 'A newer deploy was approved for this component The step will be automatically retried with a fresh plan.',
        theme: 'warn',
        title: 'Step approve plan — plan superseded',
      })
    })

    test('should return undefined for normal step states', () => {
      const step: TWorkflowStep = {
        status: {
          status: 'success',
        },
      } as TWorkflowStep

      const banner = getStepBanner(step)
      expect(banner).toBeUndefined()
    })

    test('attributes auto-skipped applies to policy without relabelling no-ops', () => {
      expect(
        getStepBanner({
          status: {
            status: 'auto-skipped',
            metadata: { cause_check: 'policy-skip-apply' },
          },
        } as TWorkflowStep)
      ).toMatchObject({
        title: 'Apply skipped by policy',
        theme: 'neutral',
      })
      expect(
        getStepBanner({
          status: { status: 'auto-skipped', metadata: { check: 'noop' } },
        } as TWorkflowStep)
      ).toBeUndefined()
    })

    test('should return undefined for step without status', () => {
      const step: TWorkflowStep = {} as TWorkflowStep

      const banner = getStepBanner(step)
      expect(banner).toBeUndefined()
    })
  })

  describe('isRetryChain', () => {
    const step = (id: string, status?: string) =>
      ({ id, name: 'runner healthy', status: { status } }) as TWorkflowStep

    test('treats a failed step followed by a clone as attempts', () => {
      expect(isRetryChain([step('a', 'error'), step('b', 'in-progress')])).toBe(
        true
      )
    })

    test('treats several exhausted attempts as attempts', () => {
      expect(
        isRetryChain([
          step('a', 'error'),
          step('b', 'error'),
          step('c', 'failed-pending-retry'),
        ])
      ).toBe(true)
    })

    // A workflow that emits the same step name twice in one group produces two
    // unstarted siblings; rendering them as attempts showed "1 previous
    // attempt" on a step that had never run.
    test('does not treat unstarted duplicates as attempts', () => {
      expect(isRetryChain([step('a', 'pending'), step('b', 'pending')])).toBe(
        false
      )
      expect(
        isRetryChain([step('a', 'not-attempted'), step('b', 'not-attempted')])
      ).toBe(false)
    })

    test('does not treat a single step as a chain', () => {
      expect(isRetryChain([step('a', 'error')])).toBe(false)
      expect(isRetryChain([])).toBe(false)
    })

    test('requires every prior sibling to have run', () => {
      expect(
        isRetryChain([
          step('a', 'error'),
          step('b', 'pending'),
          step('c', 'pending'),
        ])
      ).toBe(false)
    })
  })

  describe('bypassedSkipsInGroup', () => {
    const step = (overrides: {
      id: string
      idx: number
      status: string
      group_retry_idx?: number
      result_directive?: string
    }) =>
      ({
        id: overrides.id,
        idx: overrides.idx,
        group_retry_idx: overrides.group_retry_idx ?? 0,
        result_directive: overrides.result_directive,
        status: { status: overrides.status },
      }) as TWorkflowStep

    test('flags a later step that ran after a skip without skip-group', () => {
      const plan = step({ id: 'plan', idx: 100, status: 'user-skipped' })
      const apply = step({ id: 'apply', idx: 101, status: 'success' })
      expect(bypassedSkipsInGroup([plan, apply])).toEqual([
        { skipped: plan, ranAnyway: apply },
      ])
    })

    test('does not flag a skip-group skip', () => {
      const plan = step({
        id: 'plan',
        idx: 100,
        status: 'user-skipped',
        result_directive: 'skip-group',
      })
      const apply = step({ id: 'apply', idx: 101, status: 'discarded' })
      expect(bypassedSkipsInGroup([plan, apply])).toEqual([])
    })

    test('does not flag a later step that never started', () => {
      const plan = step({ id: 'plan', idx: 100, status: 'user-skipped' })
      const apply = step({ id: 'apply', idx: 101, status: 'pending' })
      expect(bypassedSkipsInGroup([plan, apply])).toEqual([])
    })

    test('does not compare across retry rounds', () => {
      const plan = step({
        id: 'plan',
        idx: 100,
        group_retry_idx: 0,
        status: 'user-skipped',
      })
      const retriedApply = step({
        id: 'apply-round-2',
        idx: 101,
        group_retry_idx: 1,
        status: 'success',
      })
      expect(bypassedSkipsInGroup([plan, retriedApply])).toEqual([])
    })
  })

  describe('getAccountDisplayName', () => {
    test('uses the service account name instead of the synthetic email', () => {
      expect(
        getAccountDisplayName({
          account_type: 'service',
          name: 'test',
          email: 'accobohpihwlqumrygm9ix39l1@serviceaccount.nuon.co',
        })
      ).toBe('test')
    })

    test('falls back to a service account when the name is missing', () => {
      expect(
        getAccountDisplayName({
          account_type: 'service',
          email: 'runner@serviceaccount.nuon.co',
        })
      ).toBe('a service account')
    })

    test('uses email for human accounts', () => {
      expect(
        getAccountDisplayName({
          account_type: 'auth',
          email: 'ada@example.com',
        })
      ).toBe('ada@example.com')
    })
  })

  describe('org workflow links', () => {
    test('a branch workflow opens its branch run', () => {
      expect(
        getWorkflowHref('org-1', {
          id: 'wf-1',
          owner_type: 'app_branches',
          owner_id: 'br-1',
          metadata: { app_id: 'app-1', app_branch_id: 'br-1' },
        } as TWorkflow)
      ).toBe('/org-1/apps/app-1/branches/br-1/runs/wf-1')
    })

    test('an install workflow opens the nested deployment when the new install IA is on', () => {
      expect(
        getWorkflowHref(
          'org-1',
          {
            id: 'wf-1',
            owner_type: 'installs',
            owner_id: 'inst-1',
          } as TWorkflow,
          { nested: true, appId: 'app-1' }
        )
      ).toBe('/org-1/apps/app-1/installs/inst-1/deployments/wf-1')
    })

    test('an install workflow stays on history when the new install IA is off', () => {
      expect(
        getWorkflowHref('org-1', {
          id: 'wf-1',
          owner_type: 'installs',
          owner_id: 'inst-1',
        } as TWorkflow)
      ).toBe('/org-1/installs/inst-1/history/wf-1')
    })

    test('an install update from a branch run opens that run', () => {
      expect(
        getWorkflowHref(
          'org-1',
          {
            id: 'wf-install',
            owner_type: 'installs',
            owner_id: 'inst-1',
            type: 'app_branch_config_update',
            metadata: { app_branch_run_id: 'run-1' },
          } as TWorkflow,
          { nested: true, appId: 'app-1', branchId: 'br-1' }
        )
      ).toBe('/org-1/apps/app-1/branches/br-1/runs/run-1')
    })

    test('a branch run does not fall back to an install path', () => {
      expect(
        getWorkflowHref('org-1', {
          id: 'wf-1',
          owner_type: 'app_branches',
          owner_id: 'br-1',
        } as TWorkflow)
      ).toBe('')
    })

    test('a branch approval opens its branch run', () => {
      expect(
        getApprovalHref('org-1', {
          app_id: 'app-1',
          app_branch_id: 'br-1',
          workflow_step: { install_workflow_id: 'wf-1' },
        } as TWorkflowStepApproval)
      ).toBe('/org-1/apps/app-1/branches/br-1/runs/wf-1')
    })
  })
})
