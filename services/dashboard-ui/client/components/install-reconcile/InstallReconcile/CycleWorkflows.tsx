import { Button } from '@/components/common/Button'
import { Link } from '@/components/common/Link'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Disclosure } from '@/components/diffs/Disclosure'
import { useInstallPage } from '@/hooks/use-install-path'
import type { TInstallReconcileRun } from '@/types'
import { cycleStatus, workflowName } from './history-changes'
import { useReconcileStep } from './use-reconcile-step'

type Props = { run: TInstallReconcileRun }

export const AttemptFailure = ({ message }: { message: string }) => {
  const text = (
    <Text
      variant="subtext"
      theme="neutral"
      className="whitespace-pre-wrap break-words"
    >
      {message}
    </Text>
  )
  return message.startsWith('job did not finish successfully') ||
    message.length > 180 ? (
    <Disclosure title="Execution details">{text}</Disclosure>
  ) : (
    text
  )
}

export const CycleWorkflows = ({ run }: Props) => {
  const { href } = useInstallPage()
  const openStep = useReconcileStep()
  return (
    <div className="flex flex-col gap-3">
      {!run.workflows?.length ? (
        <Text variant="subtext" theme="neutral">
          No workflows recorded.
        </Text>
      ) : null}
      {run.workflows?.map((workflow) => {
        const failures =
          run.attempts?.filter(
            (a) => a.failed && a.workflow_id === workflow.workflow_id
          ) ?? []
        const latest = failures.reduce<(typeof failures)[number] | undefined>(
          (a, b) => (!a || (b.created_at ?? '') > (a.created_at ?? '') ? b : a),
          undefined
        )
        const count = latest?.failure_count ?? failures.length
        return (
          <section key={workflow.workflow_id} className="flex flex-col gap-2">
            <div className="flex flex-wrap items-center gap-3">
              <Link href={href(`/workflows/${workflow.workflow_id}`)}>
                {workflowName(run)}
              </Link>
              {(run.workflows?.length ?? 0) > 1 ? (
                <Text variant="subtext" theme="neutral">
                  Attempt {workflow.sequence}
                </Text>
              ) : null}
              <Status status={workflow.status}>
                {cycleStatus(workflow.status)}
              </Status>
            </div>
            {latest ? (
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="flex min-w-0 flex-1 flex-col gap-1">
                  <Text variant="subtext" weight="strong">
                    {latest.name}
                  </Text>
                  {latest.failure && (
                    <AttemptFailure message={latest.failure} />
                  )}
                  {count > 1 ? (
                    <Text variant="subtext" theme="neutral">
                      {count - 1} earlier failed{' '}
                      {count === 2 ? 'attempt' : 'attempts'} in this workflow
                    </Text>
                  ) : null}
                </div>
                <Button
                  size="sm"
                  onClick={() =>
                    void openStep(latest.workflow_id!, latest.step_id!, true)
                  }
                >
                  View step
                </Button>
              </div>
            ) : null}
          </section>
        )
      })}
    </div>
  )
}
