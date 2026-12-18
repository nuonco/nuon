import { useReconcileCycle } from '@/hooks/use-install-reconcile'
import { Badge } from '@/components/common/Badge'
import { Button } from '@/components/common/Button'
import { ClickToCopy } from '@/components/common/ClickToCopy'
import { Divider } from '@/components/common/Divider'
import { Duration } from '@/components/common/Duration'
import { EmptyState } from '@/components/common/EmptyState'
import { ID } from '@/components/common/ID'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { Loading } from '@/components/common/Loading'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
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
} from './history-changes'
import { DRIFT_TYPES } from './reconcile-utils'

type Props = { run: TInstallReconcileRun }

const SOURCE_LABELS: Record<string, string> = {
  unfreeze: 'Freeze removed',
  inputs: 'Input revision',
  'drift-step': 'Drift scan',
}

export const CauseBadges = ({ causes }: { causes: Iterable<string> }) => (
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

export const Actor = ({ id }: { id?: string }) => {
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
  summarizeConfig = false,
}: {
  items?: TInstallReconcileRun['incoming']
  truncated?: boolean
  inputAction?: string
  summarizeConfig?: boolean
}) => {
  const { addPanel } = useSurfaces()
  if (!items?.length) return null
  // App config version IDs are internal outcomes; never render raw version IDs.
  const configCount = items.filter(
    (item) => item.kind === 'app-config-version'
  ).length
  const visible = items.filter((item) => item.kind !== 'app-config-version')
  if (!visible.length && !(summarizeConfig && configCount)) return null
  return (
    <div className="flex flex-col gap-3">
      {summarizeConfig && configCount ? (
        <LabeledValue label="Branch runs">
          <Text variant="subtext">
            {configCount === 1
              ? '1 branch run update'
              : `${configCount} branch run updates`}
          </Text>
        </LabeledValue>
      ) : null}
      {visible.map((item) => (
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
              size="sm"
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
  if (!kinds.size && !evidence.freezes?.length)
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
      {evidence.freezes?.map((freeze) => (
        <Text key={freeze.freeze_id} className="break-words">
          Skipped by the freeze on {freeze.origin}:{' '}
          {Object.values(freeze.resources ?? {}).join(', ')}.
          {freeze.reason && ` Reason: ${freeze.reason}`}
        </Text>
      ))}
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
              {sources.filter((s) => s.kind !== 'app-config-version').length ? (
                <Disclosure
                  title={`Source revisions (${sources.filter((s) => s.kind !== 'app-config-version').length})`}
                >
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
    <Panel {...props} heading={changeTitle(summary ?? run)} size="half">
      <div className="flex flex-col gap-6 shrink-0">
        <div className="flex flex-wrap items-center gap-3">
          <Status status={run.status}>{cycleStatus(run.status)}</Status>
          {run.id ? <ID>{run.id}</ID> : null}
          {run.active && !fromLive ? (
            <Link href={href('/reconcile/live')}>View live cycle</Link>
          ) : null}
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <LabeledValue label="Trigger">
            <Text variant="subtext">
              {cycleTrigger(run)} · From stage {run.stage ?? 1}
            </Text>
          </LabeledValue>
          <LabeledValue label={run.started_at ? 'Started' : 'Created'}>
            <Time
              variant="subtext"
              time={run.started_at ?? run.created_at}
              format="relative"
            />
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
          <LabeledValue label="Mode">
            <Text variant="subtext">{humanize(run.trigger || 'unknown')}</Text>
          </LabeledValue>
          {run.actor_id ? (
            <LabeledValue label="Started by">
              <Text variant="subtext">
                <Actor id={run.actor_id} />
              </Text>
            </LabeledValue>
          ) : null}
          {run.branch_run ? (() => {
            const subject = run.branch_run.message?.split('\n')[0]?.trim()
            const fallback =
              run.branch_run.sha?.slice(0, 8) || run.branch_run.run_id
            const label = subject || fallback
            return (
              <LabeledValue label="Branch run">
                <span className="flex flex-col gap-0.5">
                  {branch ? (
                    <Link href={branch} variant="inline">
                      <Text
                        as="span"
                        family={subject ? undefined : 'mono'}
                        variant="subtext"
                      >
                        {label}
                      </Text>
                    </Link>
                  ) : (
                    <Text
                      family={subject ? undefined : 'mono'}
                      variant="subtext"
                    >
                      {label}
                    </Text>
                  )}
                  {run.branch_run.author ? (
                    <Text variant="label" theme="neutral">
                      {run.branch_run.author}
                    </Text>
                  ) : null}
                </span>
              </LabeledValue>
            )
          })() : null}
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

        <Divider dividerWord="Changes" />
        <div className="flex flex-col gap-4">{details}</div>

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
              summarizeConfig
            />
          </>
        ) : null}
      </div>
    </Panel>
  )
}
