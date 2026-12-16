import { Button } from '@/components/common/Button'
import { Expand } from '@/components/common/Expand'
import { Text } from '@/components/common/Text'
import { TimelineEvent } from '@/components/common/TimelineEvent'
import { useSurfaces } from '@/hooks/use-surfaces'
import type { TInstallReconcileRun } from '@/types'
import { humanize } from '@/utils/string-utils'
import {
  changeKinds,
  changeTitle,
  cycleStatus,
  cycleTrigger,
} from './history-changes'

import { Actor, CauseBadges, CyclePanel } from './CyclePanel'
import { CycleWorkflows } from './CycleWorkflows'

type Props = { run: TInstallReconcileRun }

export const CycleEvent = ({ run }: Props) => {
  const { addPanel } = useSurfaces()
  const failed =
    run.attempts?.reduce(
      (n, a) => n + (a.failure_count ?? Number(!!a.failed)),
      0
    ) ?? 0
  const title = changeTitle(run)
  const trigger = cycleTrigger(run)
  return (
    <TimelineEvent
      status={run.status ?? 'unknown'}
      createdAt={run.created_at!}
      createdBy={run.actor_id ? <Actor id={run.actor_id} /> : undefined}
      title={title}
      badge={{ children: 'Cycle' }}
      actions={
        <Button
          size="sm"
          onClick={() =>
            addPanel(
              <CyclePanel cycleId={run.id!} summary={run} />,
              `cycle-${run.id}`
            )
          }
        >
          View changes
        </Button>
      }
      caption={[
        cycleStatus(run.status),
        trigger === title ? humanize(run.trigger) : trigger,
        run.stage ? `From stage ${run.stage}` : null,
        failed
          ? `${failed} failed ${failed === 1 ? 'attempt' : 'attempts'}`
          : null,
      ]
        .filter(Boolean)
        .join(' · ')}
      underline={
        <div className="flex flex-col gap-1">
          <span className="flex flex-wrap items-center gap-2">
            <CauseBadges causes={changeKinds(run)} />
          </span>
          {run.workflows?.length ? (
            <Expand
              id={`cycle-workflows-${run.id}`}
              isIconBeforeHeading
              headerClassName="!px-0 !py-1 !justify-start"
              heading={
                <Text variant="subtext" theme="neutral">
                  {run.workflows.length === 1
                    ? '1 workflow'
                    : `${run.workflows.length} workflows`}
                </Text>
              }
            >
              <div className="pb-2 pl-6 pt-2">
                <CycleWorkflows run={run} />
              </div>
            </Expand>
          ) : null}
        </div>
      }
    />
  )
}
