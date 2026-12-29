import { expect, test } from 'bun:test'
import { fireEvent, render, screen } from '@testing-library/react'
import type { TWorkflow } from '@/types'
import { DeploymentAlerts } from './DeploymentDetailContent'

test.each([false, true])(
  'shows the policy skip decision with warnings present: %s',
  (withWarnings) => {
    const workflow = {
      id: 'workflow-skip',
      status: { status: 'success' },
      steps: [
        {
          id: 'sandbox-plan',
          name: 'reprovision sandbox plan',
          status: {
            status: 'auto-skipped',
            metadata: {
              check: 'policy-skip-apply',
              skip_findings: [
                {
                  policy_id: 'policy-skip',
                  message:
                    'Sandbox apply deferred until the maintenance window.',
                },
              ],
              warn_violations: withWarnings
                ? [
                    {
                      policy_id: 'policy-warn',
                      message: 'Review instance size.',
                    },
                  ]
                : [],
              passed_policy_ids: ['policy-tags'],
            },
          },
        },
      ],
    } as TWorkflow

    render(
      <DeploymentAlerts
        workflow={workflow}
        failedSteps={[]}
        hasResponded={() => false}
      />
    )

    expect(screen.getAllByText('Sandbox policy report')).toHaveLength(1)
    expect(screen.getByText('Apply skipped by policy')).toBeDefined()
    expect(screen.queryByText('1 warning') !== null).toBe(withWarnings)
    expect(
      screen.queryByText('Sandbox apply deferred until the maintenance window.')
    ).toBeNull()

    fireEvent.click(screen.getByRole('button', { expanded: false }))

    expect(
      screen.getByText('Sandbox apply deferred until the maintenance window.')
    ).toBeDefined()
    expect(screen.queryByText('All passed')).toBeNull()
    expect(screen.queryByText('Review instance size.') !== null).toBe(
      withWarnings
    )
  }
)
