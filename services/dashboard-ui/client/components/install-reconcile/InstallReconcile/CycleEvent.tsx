import { useReconcileCycle } from '@/hooks/use-install-reconcile'
import { Badge } from '@/components/common/Badge'
import { Button } from '@/components/common/Button'
import { ClickToCopy } from '@/components/common/ClickToCopy'
import { Divider } from '@/components/common/Divider'
import { Duration } from '@/components/common/Duration'
import { Expand } from '@/components/common/Expand'
import { EmptyState } from '@/components/common/EmptyState'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { Loading } from '@/components/common/Loading'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { TimelineEvent } from '@/components/common/TimelineEvent'
import { useOriginHref } from '@/components/install-alignment/LiveBuild'
import { DiffSection } from '@/components/diffs/DiffSection'
import { Disclosure } from '@/components/diffs/Disclosure'
import {
  ReconcileInputsPanel,
  useReconcileInputs,
} from '@/components/install-reconcile/ReconcileInputsPanel'
import { cycleInputDiff } from '../ReconcileInputsPanel/input-diff'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import { useAuth } from '@/hooks/use-auth'
import { useInstallPage } from '@/hooks/use-install-path'
import { useSurfaces } from '@/hooks/use-surfaces'
import type { TInstallReconcileRun } from '@/types'
import { humanize } from '@/utils/string-utils'
import {
  changeKinds,
  changeTitle,
  cycleOutputDiff,
  cycleStatus,
  cycleTrigger,
  outputPath,
  workflowName,
} from './history-changes'
import { DRIFT_TYPES } from './reconcile-utils'
import { useReconcileStep } from './use-reconcile-step'

type Props = { run: TInstallReconcileRun }

const SOURCE_LABELS: Record<string, string> = {
  'app-config-version': 'Config version',
  inputs: 'Input revision',
  'drift-step': 'Drift scan',
}

const CauseBadges = ({ causes }: { causes: Iterable<string> }) => (
  <>
    {DRIFT_TYPES.filter(({ key }) => [...causes].includes(key)).map(
      ({ key, label, theme }) => (
        <Badge key={key} theme={theme}>
          {label}
        </Badge>
      )
    )}
  </>
)

const Actor = ({ id }: { id?: string }) => {
  const { user } = useAuth()
  if (!id) return null
  return id === user?.sub ? (
    <>you</>
  ) : (
    <Text as="span" family="mono" variant="subtext">
      {id}
    </Text>
  )
}

const Revision = ({ children }: { children: string }) => (
  <ClickToCopy>
    <Text family="mono" variant="subtext" className="break-all">
      {children}
    </Text>
  </ClickToCopy>
)

const Sources = ({
  items,
  truncated,
  inputAction = 'View input changes',
}: {
  items?: TInstallReconcileRun['incoming']
  truncated?: boolean
  inputAction?: string
}) => {
  const { addPanel } = useSurfaces()
  if (!items?.length) return null
  return (
    <div className="flex flex-col gap-2">
      {items.map((item) => (
        <div
          key={`${item.kind}:${item.id}`}
          className="flex flex-wrap items-center gap-3"
        >
          <LabeledValue
            label={SOURCE_LABELS[item.kind!] ?? humanize(item.kind)}
          >
            {item.id ? <Revision>{item.id}</Revision> : null}
          </LabeledValue>
          {item.kind === 'inputs' && item.id ? (
            <Button
              onClick={() =>
                addPanel(
                  <ReconcileInputsPanel revisionId={item.id} />,
                  `input-revision-${item.id}`
                )
              }
            >
              {inputAction}
            </Button>
          ) : null}
        </div>
      ))}
      {truncated ? (
        <Text variant="subtext" theme="neutral">
          More changes arrived than were recorded.
        </Text>
      ) : null}
    </div>
  )
}

const sections = [
  {
    key: 'template-change',
    title: 'Template changes',
    source: 'app-config-version',
  },
  { key: 'inputs-change', title: 'Input changes', source: 'inputs' },
  { key: 'upstream-output-change', title: 'Output changes', source: 'outputs' },
  { key: 'state-drift', title: 'State drift', source: 'drift-step' },
]

type ChangeProps = Props & {
  inputs?: Partial<
    Pick<
      ReturnType<typeof useReconcileInputs>,
      'revision' | 'previous' | 'isLoading' | 'error' | 'refetch'
    >
  >
  deployHref?: (component: string, deploy: string) => string | undefined
}

export const CycleChanges = ({ run, inputs, deployHref }: ChangeProps) => {
  const { evidence } = run
  const kinds = changeKinds(run)
  if (!evidence)
    return (
      <Text variant="subtext" theme="neutral">
        Nuon didn’t record changes for this cycle.
      </Text>
    )
  if (!kinds.size)
    return (
      <Text variant="subtext" theme="neutral">
        No changes recorded at the start of this cycle.
      </Text>
    )
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <Text weight="strong">Change summary</Text>
        <CauseBadges causes={kinds} />
      </div>
      {sections
        .filter(({ key }) => kinds.has(key))
        .map(({ key, title, source }) => {
          const sources =
            evidence.sources?.filter((s) => s.kind === source) ?? []
          const resources =
            evidence.resources?.filter(
              (r) =>
                r.causes?.includes(key) ||
                (key === 'inputs-change' && r.input_names?.length) ||
                (key === 'upstream-output-change' && r.output_names?.length)
            ) ?? []
          return (
            <section
              key={key}
              aria-label={title}
              className="flex flex-col gap-3"
            >
              {!resources.length && <Text weight="strong">{title}</Text>}
              {resources.map((r) => {
                const names =
                  key === 'inputs-change' ? (r.input_names ?? []) : []
                const outputs =
                  key === 'upstream-output-change' ? (r.output_names ?? []) : []
                const applied = run.input_changes?.[r.resource_id ?? '']
                const saved = cycleInputDiff(
                  names,
                  inputs?.previous,
                  inputs?.revision
                )
                const { before, after, namesOnly } = outputs.length
                  ? cycleOutputDiff(
                      outputs,
                      r.resource_id
                        ? run.output_changes?.[r.resource_id]
                        : undefined
                    )
                  : cycleInputDiff(
                      names,
                      {
                        values: Object.fromEntries(
                          Object.entries(applied ?? {}).map(([k, v]) => [
                            k,
                            v.old,
                          ])
                        ),
                      },
                      {
                        values: Object.fromEntries(
                          Object.entries(applied ?? {}).map(([k, v]) => [
                            k,
                            v.new,
                          ])
                        ),
                      }
                    )
                const groups = Object.groupBy(
                  outputs,
                  (path) =>
                    `${outputPath.exec(path)?.[1] ?? ''}:${r.output_deploy_ids?.[path] ?? ''}`
                )
                const hasDetails =
                  names.length ||
                  outputs.length ||
                  (key === 'template-change' &&
                    (r.applied_deploy_id || r.expected_build_id)) ||
                  (key === 'state-drift' && r.drift_check_id)
                return (
                  <div key={r.resource_id} className="flex flex-col gap-2">
                    <DiffSection
                      title={r.resource_name || r.resource_id}
                      description={[
                        title,
                        r.stage != null && `Stage ${r.stage}`,
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                      operation="update"
                      defaultOpen
                      before={before}
                      after={after}
                      lineNumbers={false}
                      search={false}
                      defaultWrap
                      note={
                        <div className="flex flex-col gap-2">
                          {!hasDetails && (
                            <Text variant="subtext">
                              {key === 'template-change'
                                ? 'No previous deployment was recorded to compare with this configuration.'
                                : 'No additional changes were recorded for this resource.'}
                            </Text>
                          )}
                          {key === 'template-change' ? (
                            <div className="flex flex-wrap gap-4">
                              {r.applied_deploy_id ? (
                                <LabeledValue label="Previous deploy">
                                  <Revision>{r.applied_deploy_id}</Revision>
                                </LabeledValue>
                              ) : null}
                              {r.expected_build_id ? (
                                <LabeledValue label="Target build">
                                  <Revision>{r.expected_build_id}</Revision>
                                </LabeledValue>
                              ) : null}
                            </div>
                          ) : null}
                          {before.length || after.length ? (
                            <Text variant="subtext">
                              {outputs.length
                                ? 'Previously consumed → source deploy at cycle start'
                                : 'Last applied → cycle target'}
                            </Text>
                          ) : null}
                          {namesOnly.length ? (
                            <div className="flex flex-wrap items-center gap-2">
                              <Text variant="subtext">
                                {outputs.length
                                  ? 'Output values unavailable:'
                                  : 'No applied comparison available:'}
                              </Text>
                              {namesOnly.map((name) => (
                                <Text
                                  key={name}
                                  family="mono"
                                  variant="subtext"
                                >
                                  {name}
                                </Text>
                              ))}
                            </div>
                          ) : null}
                          {names.length > 0 && !r.applied_deploy_id && (
                            <Text variant="subtext" theme="neutral">
                              No previous deployment was recorded for this
                              resource.
                            </Text>
                          )}
                          {Object.entries(groups).map(([id, paths]) => {
                            const producer = outputPath.exec(paths![0])?.[1]
                            const deploy = r.output_deploy_ids?.[paths![0]]
                            const link =
                              producer &&
                              deploy &&
                              deployHref?.(producer, deploy)
                            return (
                              <div
                                key={id}
                                className="flex flex-wrap items-center justify-between gap-2"
                              >
                                {producer && (
                                  <Text variant="subtext">
                                    Source: {producer}
                                  </Text>
                                )}
                                {link ? (
                                  <Link href={link} textVariant="subtext">
                                    View source deploy
                                  </Link>
                                ) : deploy ? (
                                  <Revision>{deploy}</Revision>
                                ) : null}
                              </div>
                            )
                          })}
                          {key === 'state-drift' && r.drift_check_id ? (
                            <LabeledValue label="Drift scan">
                              <Revision>{r.drift_check_id}</Revision>
                            </LabeledValue>
                          ) : null}
                        </div>
                      }
                    />
                    {saved.before || saved.after ? (
                      <DiffSection
                        title="Compare saved revisions"
                        description="Previous saved revision → pinned revision"
                        operation="update"
                        defaultOpen={false}
                        before={saved.before}
                        after={saved.after}
                        lineNumbers={false}
                        search={false}
                        defaultWrap
                      />
                    ) : null}
                  </div>
                )
              })}
              {key === 'inputs-change' && inputs?.isLoading ? (
                <Loading />
              ) : null}
              {key === 'inputs-change' && inputs?.error ? (
                <Button onClick={() => void inputs.refetch?.()}>
                  Retry input comparison
                </Button>
              ) : null}
              {sources.length ? (
                <Disclosure title={`Source revisions (${sources.length})`}>
                  <Sources items={sources} />
                </Disclosure>
              ) : null}
              {!sources.length && !resources.length ? (
                <Text variant="subtext" theme="neutral">
                  No further details recorded.
                </Text>
              ) : null}
            </section>
          )
        })}
      {evidence.sources_truncated ? (
        <Text variant="subtext" theme="neutral">
          Only some revisions were recorded.
        </Text>
      ) : null}
    </>
  )
}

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

const CycleWorkflows = ({ run }: Props) => {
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

export const CyclePanel = ({
  cycleId,
  summary,
  fromLive,
  ...props
}: IPanel & {
  cycleId: string
  summary?: TInstallReconcileRun
  fromLive?: boolean
}) => {
  const { org, install, href } = useInstallPage()
  const { addPanel } = useSurfaces()
  const originHref = useOriginHref()
  const cycle = useReconcileCycle(
    org.id,
    install.id,
    cycleId,
    !!props.isVisible
  )
  const run = cycle.data ?? summary
  const branch = originHref({ run: run?.branch_run })
  const inputs = useReconcileInputs({
    revisionId: run?.inputs_id,
    isVisible:
      !!props.isVisible &&
      !!run?.inputs_id &&
      changeKinds(run).has('inputs-change'),
  })
  const details = cycle.data ? (
    <CycleChanges
      run={cycle.data}
      inputs={inputs}
      deployHref={(name, deploy) => {
        const component = install.install_components?.find(
          (item) => item.component?.name === name
        )
        return component?.component_id
          ? href(`/components/${component.component_id}/deploys/${deploy}`)
          : undefined
      }}
    />
  ) : cycle.isError ? (
    <EmptyState
      variant="diagram"
      size="sm"
      emptyTitle="Cycle details failed to load"
      emptyMessage="Try again to load this cycle."
      action={<Button onClick={() => void cycle.refetch()}>Try again</Button>}
    />
  ) : (
    <Loading variant="large" />
  )
  if (!run)
    return (
      <Panel {...props} heading="Previous cycle" size="half">
        {details}
      </Panel>
    )

  return (
    <Panel
      {...props}
      heading={`Cycle: ${changeTitle(summary ?? run)}`}
      size="half"
    >
      <div className="flex flex-col gap-4 shrink-0">
        <div className="flex flex-wrap items-center gap-3">
          <Status status={run.status}>{cycleStatus(run.status)}</Status>
          <Text variant="subtext">
            {cycleTrigger(run)} · From stage {run.stage ?? 1}
          </Text>
          <Time
            variant="subtext"
            time={run.started_at ?? run.created_at}
            format="relative"
          />
          {run.active && !fromLive ? (
            <Link href={href('/reconcile/live')}>View live cycle</Link>
          ) : null}
        </div>
        {details}
        <Disclosure title="Cycle details">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 py-3">
            <LabeledValue label={run.started_at ? 'Started' : 'Created'}>
              <Time variant="subtext" time={run.started_at ?? run.created_at} />
            </LabeledValue>
            <LabeledValue label="Duration">
              {run.finished_at ? (
                <Duration
                  beginTime={run.started_at ?? run.created_at}
                  endTime={run.finished_at}
                  durationUnits={['hours', 'minutes', 'seconds']}
                />
              ) : (
                <Text variant="subtext">
                  {run.active ? 'In progress' : 'Not recorded'}
                </Text>
              )}
            </LabeledValue>
            <LabeledValue label="Cycle ID">
              <Revision>{run.id}</Revision>
            </LabeledValue>
            <LabeledValue label="Mode">
              <Text variant="subtext">
                {humanize(run.trigger || 'unknown')}
              </Text>
            </LabeledValue>
            {run.actor_id ? (
              <LabeledValue label="Started by">
                <Text variant="subtext">
                  <Actor id={run.actor_id} />
                </Text>
              </LabeledValue>
            ) : null}
            {run.branch_run ? (
              <LabeledValue label="Configuration">
                <span className="flex flex-col gap-1">
                  {branch ? (
                    <Link href={branch} variant="inline">
                      <Text as="span" family="mono" variant="subtext">
                        {run.branch_run.sha?.slice(0, 8) ||
                          run.branch_run.run_id}
                      </Text>
                    </Link>
                  ) : (
                    <Text family="mono" variant="subtext">
                      {run.branch_run.sha?.slice(0, 8) || run.branch_run.run_id}
                    </Text>
                  )}
                  <Text variant="subtext" theme="neutral">
                    {run.branch_run.message?.split('\n')[0]}
                  </Text>
                </span>
              </LabeledValue>
            ) : null}
          </div>
          {run.predecessor ? (
            <Button
              className="self-start"
              onClick={() =>
                addPanel(
                  <CyclePanel cycleId={run.predecessor!} />,
                  `cycle-${run.predecessor}`
                )
              }
            >
              View previous cycle
            </Button>
          ) : null}
        </Disclosure>
        {run.incoming?.length ? (
          <>
            <Divider dividerWord="Saved during this cycle" />
            <Text variant="subtext" theme="neutral">
              These changes arrived after the cycle started and were not
              included.
            </Text>
            <Sources
              items={run.incoming}
              truncated={run.incoming_truncated}
              inputAction="View later revision"
            />
          </>
        ) : null}
      </div>
    </Panel>
  )
}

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
      title={`Cycle: ${title}`}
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
