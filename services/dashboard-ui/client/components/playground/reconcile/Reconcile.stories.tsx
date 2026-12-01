import { useEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import {
  ReactFlow,
  ReactFlowProvider,
  Handle,
  Position,
  MarkerType,
  useReactFlow,
  useStore,
  type Node,
  type NodeProps,
} from '@xyflow/react'
import dagre from '@dagrejs/dagre'
import '@xyflow/react/dist/style.css'
import { TemplateChangesContent } from '@/components/branches/ConfigChanges/TemplateChangesButton'
import { RunRef } from '@/components/install-alignment/LiveBuild/LiveBuild'
import { NewInstallHeader } from '@/components/installs/NewInstallHeader/NewInstallHeader'
import { InstallBranchBanner } from '@/components/installs/InstallBranchBanner/InstallBranchBanner'
import { SubNav } from '@/components/navigation/SubNav'
import { PageLayout } from '@/components/layout/PageLayout'
import { PageContent } from '@/components/layout/PageContent'
import { PageSidebarProvider } from '@/providers/page-sidebar-provider'
import { Badge } from '@/components/common/Badge'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Card } from '@/components/common/Card'
import { EmptyState } from '@/components/common/EmptyState'
import { Expand } from '@/components/common/Expand'
import { Icon } from '@/components/common/Icon'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { Loading } from '@/components/common/Loading'
import { BreadcrumbProvider } from '@/providers/breadcrumb-provider'
import { NotificationProvider } from '@/providers/notification-provider'
import { CheckboxInput } from '@/components/common/form/CheckboxInput'
import { RadioInput } from '@/components/common/form/RadioInput'
import { RadioFilterDropdown } from '@/components/common/RadioFilterDropdown'
import { SearchInput } from '@/components/common/SearchInput'
import { Table } from '@/components/common/Table'
import { Tabs } from '@/components/common/Tabs'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { ToggleButton } from '@/components/common/ToggleButton'
import { PageSection } from '@/components/layout/PageSection'
import { SectionHeader } from '@/components/layout/SectionHeader'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import { useSurfaces } from '@/hooks/use-surfaces'
import { useDashboardPreferences } from '@/hooks/use-dashboard-preferences'
import { DashboardPreferencesContext } from '@/providers/dashboard-preferences-provider'
import {
  installBase,
  installNavLinks,
  mockInstall,
  dependencies,
  resources,
  reconcilePlans,
  runs,
  runsBehind,
  scopeFor,
  type TResource,
} from './fixtures'

export default { title: 'Playground / Installs / Reconcile', fullBleed: true }

const syncLabels = {
  template: 'Desired app branch run',
  inputs: 'Install inputs',
  outputs: 'Outputs',
  state: 'State drift reconcile',
}
type TSyncChoices = Record<keyof typeof syncLabels, boolean>

const RunsBehind = ({
  resource,
  onClick,
}: {
  resource: TResource
  onClick?: () => void
}) => {
  const behind = runsBehind(resource)
  return behind ? (
    <Link
      href="#run"
      className="nodrag nopan"
      onClick={(event) => {
        event.stopPropagation()
        if (onClick) {
          event.preventDefault()
          onClick()
        }
      }}
    >
      {behind} app branch {behind === 1 ? 'run' : 'runs'} behind
    </Link>
  ) : (
    <Text variant="subtext" theme="neutral">
      Desired run applied
    </Text>
  )
}

const ChangeStatus = ({ resource }: { resource: TResource }) => {
  const changed = resource.file || resource.inputs || resource.outputs
  return (
    <Badge
      size="sm"
      theme={
        changed || resource.drift
          ? 'warn'
          : resource.verified
            ? 'success'
            : 'neutral'
      }
    >
      {resource.drift
        ? 'State drift'
        : changed
          ? 'Changes not applied'
          : resource.verified
            ? 'Synced'
            : 'Unverified'}
    </Badge>
  )
}

type TResourceNode = Node<{
  resource: TResource
  inspect: () => void
  reconcile: () => void
}>
const ResourceNode = ({ data }: NodeProps<TResourceNode>) => (
  <Card elevation="1" className="w-72 !p-3 !gap-2 pointer-events-auto">
    <Handle type="target" position={Position.Top} />
    <div className="flex items-center justify-between gap-2">
      <Button
        variant="ghost"
        className="nodrag nopan"
        aria-label={`Inspect ${data.resource.id}`}
        onClick={(event) => {
          event.stopPropagation()
          data.inspect()
        }}
      >
        <Icon
          variant={data.resource.kind === 'Stack' ? 'StackIcon' : 'CubeIcon'}
        />
        <Text family="mono" weight="strong">
          {data.resource.id}
        </Text>
      </Button>
      <ChangeStatus resource={data.resource} />
    </div>
    <RunsBehind resource={data.resource} onClick={data.inspect} />
    <Text variant="subtext" theme="neutral">
      {data.resource.file ? 'Template changes' : 'Template unchanged'}
      {data.resource.inputs ? ' · Inputs changed' : ''}
      {data.resource.outputs ? ' · Outputs changed' : ''}
    </Text>
    <Text variant="label" theme={data.resource.drift ? 'warn' : 'neutral'}>
      {data.resource.kind === 'Stack'
        ? 'Cloud state unverified · customer applies'
        : data.resource.drift
          ? 'State drift detected · 09:15 UTC'
          : data.resource.verified
            ? 'No drift detected · 09:15 UTC'
            : 'Cloud evidence in details'}
    </Text>
    <div className="flex items-center justify-between gap-2 pt-2 nodrag nopan">
      <Button
        variant="ghost"
        aria-label={`View changes for ${data.resource.id}`}
        onClick={data.inspect}
      >
        View changes
      </Button>
      <Button
        aria-label={`Reconcile ${data.resource.id}`}
        onClick={data.reconcile}
      >
        Reconcile…
      </Button>
    </div>
    <Handle type="source" position={Position.Bottom} />
  </Card>
)
const nodeTypes = { resource: ResourceNode }
const positions = (() => {
  const graph = new dagre.graphlib.Graph().setGraph({
    rankdir: 'TB',
    ranksep: 48,
    nodesep: 40,
  })
  graph.setDefaultEdgeLabel(() => ({}))
  resources.forEach(({ id }) => graph.setNode(id, { width: 288, height: 224 }))
  dependencies.forEach(([from, to]) => graph.setEdge(from, to))
  dagre.layout(graph)
  return Object.fromEntries(
    resources.map(({ id }) => {
      const { x, y } = graph.node(id)
      return [id, { x: x - 144, y: y - 112 }]
    })
  )
})()

const CanvasControls = () => {
  const { fitView, zoomIn, zoomOut, setViewport } = useReactFlow()
  const width = useStore((state) => state.width)
  const initialized = useRef(false)
  const readableViewport = {
    x: width / 2 - positions.stack.x - 144,
    y: 24 - positions.stack.y,
    zoom: 1,
  }
  useEffect(() => {
    if (!width || initialized.current) return
    initialized.current = true
    // Initialize once; resizing and filtering must not undo the user's pan/zoom.
    setViewport({
      x: width / 2 - positions.stack.x - 144,
      y: 24 - positions.stack.y,
      zoom: 1,
    })
  }, [width, setViewport])
  return (
    <div
      role="toolbar"
      aria-label="Graph controls"
      className="absolute bottom-8 right-3 z-10 flex gap-1 bg-background rounded-md border"
    >
      <Button variant="ghost" onClick={() => zoomOut()} aria-label="Zoom out">
        <Icon variant="MinusIcon" />
      </Button>
      <Button
        variant="ghost"
        onClick={() => setViewport(readableViewport)}
        aria-label="Readable view at 100 percent"
      >
        100%
      </Button>
      <Button
        variant="ghost"
        onClick={() => fitView({ padding: 0.08 })}
        aria-label="Fit graph"
      >
        <Icon variant="CornersOutIcon" />
      </Button>
      <Button variant="ghost" onClick={() => zoomIn()} aria-label="Zoom in">
        <Icon variant="PlusIcon" />
      </Button>
    </div>
  )
}

const ChangePreview = ({
  resource,
  category,
}: {
  resource: TResource
  category: keyof TSyncChoices | 'plan'
}) => {
  const preferences = useDashboardPreferences()
  const [diffWrap, setDiffWrap] = useState<'scroll' | 'wrap'>('wrap')
  const content =
    category === 'template'
      ? resource.file
      : category === 'plan'
        ? reconcilePlans[resource.id]
        : category === 'state'
          ? resource.drift && {
              before: resource.drift.expected,
              after: resource.drift.observed,
            }
          : resource[category]
  const name =
    category === 'template'
      ? (resource.file?.path ?? resource.id)
      : `${resource.id}.${category}`
  const label =
    category === 'template'
      ? 'Template changes'
      : category === 'plan'
        ? 'Illustrative plan'
        : category === 'state'
          ? 'State drift'
          : syncLabels[category]
  return (
    <div className="flex flex-col gap-4 py-4">
      <Text variant="subtext" theme="neutral">
        {category === 'template'
          ? 'Net changes from this resource’s last-applied run to its desired run. The ACV determines the build.'
          : category === 'plan'
            ? 'Observed or applied values compared with the proposed target. Example changes, not a runner-generated plan.'
            : category === 'inputs'
              ? 'Last-applied inputs compared with saved inputs. Fictional historical snapshots for this prototype.'
              : category === 'state'
                ? 'Expected state from the last-applied deployment compared with observed state at the scan. Removed lines are expected; added lines are observed, not proposed changes.'
                : 'Outputs this resource consumes from its stack, sandbox or components, compared with the values it last consumed. Only relevant sources are shown; these are not outputs it produces.'}
      </Text>
      {category === 'state' && resource.drift ? (
        <LabeledValue label="Drift scan · example evidence">
          <Time time={resource.drift.checkedAt} format="long-datetime" />
        </LabeledValue>
      ) : null}
      {content ? (
        <DashboardPreferencesContext.Provider
          value={{
            ...preferences,
            planSections: 'expanded',
            diffWrap,
            setDiffWrap,
          }}
        >
          <TemplateChangesContent
            sections={[
              {
                name: label,
                sectionKey: category,
                additions: 0,
                removals: 0,
                changed: 1,
                grouped: true,
                fields: [],
                entities: [
                  {
                    name,
                    op: 'change',
                    fields: [],
                    content: {
                      op: 'change',
                      before: content.before,
                      after: content.after,
                    },
                  },
                ],
              },
            ]}
            previousSha={
              category === 'template' ? runs[resource.applied].sha : undefined
            }
            sha={category === 'template' ? runs.desired.sha : undefined}
          />
        </DashboardPreferencesContext.Provider>
      ) : (
        <Banner theme="neutral">
          <Text variant="subtext">
            {category === 'template'
              ? 'No template changes'
              : `No ${label.toLowerCase()} differences`}{' '}
            in this example.
          </Text>
        </Banner>
      )}
      <Text variant="subtext" theme="neutral">
        {category === 'state'
          ? 'This scan is a snapshot, not a live guarantee. Select State drift reconcile below to plan repairs against the configuration you choose. A fresh plan and post-deployment verification are still required.'
          : category === 'plan'
            ? 'Use outputs produced by this reconciliation. Values not yet known become available after the producing resource completes.'
            : 'This comparison is not an infrastructure deployment plan.'}
      </Text>
    </div>
  )
}

const ResourcePanel = ({
  resource,
  ...props
}: Omit<IPanel, 'resource'> & { resource: TResource }) => {
  const [choices, setChoices] = useState<TSyncChoices>({
    template: false,
    inputs: false,
    outputs: false,
    state: false,
  })
  const [downstream, setDownstream] = useState(false)
  const { addPanel } = useSurfaces()
  const included = scopeFor(resource.id, downstream)
  const hasDependents = scopeFor(resource.id, true).length > 1
  const available = {
    template: resource.applied !== 'desired',
    inputs: Boolean(resource.inputs),
    outputs: Boolean(resource.outputs),
    state: Boolean(resource.drift),
  }
  const selected = Object.values(choices).some(Boolean)
  return (
    <Panel
      {...props}
      size="half"
      heading={`${resource.id} · Prepare reconciliation`}
      footer={
        <div className="flex items-center justify-between gap-4 w-full">
          <Text variant="subtext" theme="neutral">
            Draft only · nothing will deploy
          </Text>
          <Button
            variant="primary"
            disabled={!selected}
            tooltipProps={
              !selected
                ? { tipContent: 'Choose at least one change to sync.' }
                : undefined
            }
            onClick={() =>
              addPanel(
                <ReviewPanel
                  resource={resource}
                  choices={choices}
                  downstream={downstream}
                />
              )
            }
          >
            Review draft
          </Button>
        </div>
      }
    >
      <div className="flex flex-col gap-6">
        <div>
          <Button
            onClick={() => addPanel(<AllChangesPanel resource={resource} />)}
          >
            Reconcile all changes
          </Button>
        </div>
        <div className="grid grid-cols-1 xl:grid-cols-2 gap-4">
          <LabeledValue label={`Last applied to ${resource.id}`}>
            <RunRef origin={{ run: runs[resource.applied] }} href="#run" />
            <Text variant="subtext" theme="neutral">
              Applied{' '}
              <Time
                time={resource.appliedAt}
                format="relative"
                variant="subtext"
              />
            </Text>
          </LabeledValue>
          <LabeledValue label="Desired app branch run · main">
            <RunRef origin={{ run: runs.desired }} href="#run" />
          </LabeledValue>
          <LabeledValue label="Runs behind">
            <RunsBehind resource={resource} />
          </LabeledValue>
        </div>
        <section aria-label="Preview changes" data-testid="change-previews">
          <Tabs
            naturalHeight
            tabControlsClassName="overflow-x-auto"
            tabLabels={{
              template: 'Template changes',
              inputs: 'Install inputs',
              outputs: 'Outputs',
              state: 'State drift',
            }}
            tabs={{
              template: (
                <ChangePreview resource={resource} category="template" />
              ),
              inputs: <ChangePreview resource={resource} category="inputs" />,
              ...(resource.kind !== 'Stack'
                ? {
                    outputs: (
                      <ChangePreview resource={resource} category="outputs" />
                    ),
                  }
                : {}),
              ...(resource.drift
                ? {
                    state: (
                      <ChangePreview resource={resource} category="state" />
                    ),
                  }
                : {}),
            }}
          />
        </section>
        <fieldset
          className="flex flex-col gap-2 border-t pt-4"
          data-testid="sync-choices"
        >
          <legend>
            <Text weight="strong">What to sync</Text>
          </legend>
          {(Object.keys(syncLabels) as (keyof TSyncChoices)[])
            .filter((key) => key !== 'outputs' || resource.kind !== 'Stack')
            .filter((key) => key !== 'state' || resource.drift)
            .map((key) => (
              <CheckboxInput
                key={key}
                checked={choices[key]}
                disabled={!available[key]}
                onChange={(event) =>
                  setChoices((current) => ({
                    ...current,
                    [key]: event.target.checked,
                  }))
                }
                labelProps={{
                  labelText: (
                    <span>
                      {syncLabels[key]}
                      {!available[key] ? ' · No changes' : ''}
                    </span>
                  ),
                }}
              />
            ))}
          <Text variant="subtext" theme="neutral">
            Unchecked configuration sources keep their last-applied values.
            Builds stay pinned to the selected ACV.
            {resource.drift
              ? ' Select only State drift reconcile to repair infrastructure without taking newer run, input or output changes.'
              : ''}
          </Text>
        </fieldset>
        <fieldset className="flex flex-col gap-2 border-t pt-4">
          <legend>
            <Text weight="strong">Resources to deploy</Text>
          </legend>
          <RadioInput
            name={`deploy-${resource.id}`}
            checked={!downstream}
            onChange={() => setDownstream(false)}
            labelProps={{ labelText: 'This resource only' }}
          />
          <RadioInput
            name={`deploy-${resource.id}`}
            checked={downstream}
            disabled={!hasDependents}
            onChange={() => setDownstream(true)}
            labelProps={{ labelText: 'This resource and its dependents' }}
          />
          <Text variant="subtext" theme="neutral">
            {downstream
              ? `Also deploy: ${included
                  .filter(({ id }) => id !== resource.id)
                  .map(({ id }) => id)
                  .join(
                    ', '
                  )}. Dependents consume new upstream outputs and keep their applied app branch runs and install inputs.`
              : hasDependents
                ? 'Dependents keep their previously consumed outputs until they are deployed.'
                : 'This resource has no dependents.'}
          </Text>
        </fieldset>
        {resource.kind === 'Stack' ? (
          <Banner theme="warn">
            <Text variant="subtext">
              Generating a stack template does not apply it. The customer must
              run the template; phone home does not verify current cloud state.
            </Text>
          </Banner>
        ) : null}
      </div>
    </Panel>
  )
}

const ReviewPanel = ({
  resource,
  choices,
  downstream,
  ...props
}: Omit<IPanel, 'resource'> & {
  resource: TResource
  choices: TSyncChoices
  downstream: boolean
}) => {
  const included = scopeFor(resource.id, downstream)
  const ids = new Set(included.map(({ id }) => id))
  const prerequisites = [
    ...new Set(
      dependencies
        .filter(([from, to]) => !ids.has(from) && ids.has(to))
        .map(([from]) => from)
    ),
  ]
  const stageFor = (id: string): number =>
    Math.max(
      0,
      ...dependencies
        .filter(([from, to]) => to === id && ids.has(from))
        .map(([from]) => stageFor(from) + 1)
    )
  const stages = included.reduce<TResource[][]>((result, item) => {
    const stage = stageFor(item.id)
    result[stage] ??= []
    result[stage].push(item)
    return result
  }, [])
  const retained = [
    !choices.template && 'App branch run and pinned build',
    !choices.inputs && 'Install inputs',
    resource.kind !== 'Stack' && !choices.outputs && 'Outputs',
  ].filter(Boolean)
  const unselectedDrift = included.filter(
    ({ id, drift }) => drift && (id !== resource.id || !choices.state)
  )
  return (
    <Panel {...props} size="half" heading="Review reconciliation draft">
      <div className="flex flex-col gap-6">
        <Banner theme="info">
          <Text variant="subtext">Design prototype · nothing will deploy.</Text>
        </Banner>
        <section
          aria-label="Deployment sequence"
          className="flex flex-col gap-4"
        >
          <Text weight="strong">Deployment sequence</Text>
          <ol className="flex flex-col gap-6 list-decimal pl-5">
            {stages.map((stage, index) => {
              const names = stage.map(({ id }) => id).join(', ')
              const waitsFor = [
                ...new Set(
                  dependencies
                    .filter(
                      ([from, to]) =>
                        ids.has(from) && stage.some(({ id }) => id === to)
                    )
                    .map(([from]) => from)
                ),
              ]
              return (
                <li key={index}>
                  <div className="flex flex-col gap-2 pl-1">
                    <Text weight="strong">
                      {index === 0
                        ? resource.kind === 'Stack'
                          ? 'Prepare stack template'
                          : choices.state &&
                              !choices.template &&
                              !choices.inputs &&
                              !choices.outputs
                            ? `Reconcile state drift on ${names}`
                            : `Update ${names}`
                        : stage[0].kind === 'Sandbox'
                          ? `Reprovision ${names}`
                          : `Redeploy ${names}`}
                    </Text>
                    {index === 0 ? (
                      <>
                        <Text variant="subtext">
                          Sync:{' '}
                          {(Object.keys(syncLabels) as (keyof TSyncChoices)[])
                            .filter((key) => choices[key])
                            .map((key) => syncLabels[key])
                            .join(', ')}
                          .
                        </Text>
                        {choices.template ? (
                          <RunRef origin={{ run: runs.desired }} href="#run" />
                        ) : null}
                        {choices.state ? (
                          <Text variant="subtext" theme="neutral">
                            Plan repairs against the selected run, inputs and
                            outputs, retaining last-applied values where
                            unchecked. Review the fresh plan before applying;
                            verify state afterward.
                          </Text>
                        ) : null}
                        {resource.kind === 'Stack' ? (
                          <Text variant="subtext" theme="neutral">
                            The customer must apply the template. Generating it
                            does not apply the change.
                            {included.length > 1
                              ? ' Confirm application before continuing to sandbox.'
                              : ''}
                          </Text>
                        ) : null}
                      </>
                    ) : (
                      <Text variant="subtext" theme="neutral">
                        After {waitsFor.join(', ')}{' '}
                        {waitsFor.length === 1 ? 'completes' : 'complete'},
                        consume updated outputs.
                      </Text>
                    )}
                  </div>
                </li>
              )
            })}
          </ol>
        </section>
        <LabeledValue label="What stays unchanged">
          <div className="flex flex-col gap-3" data-testid="unchanged-summary">
            <Text variant="subtext">
              <strong>{resource.id}:</strong>{' '}
              {retained.length
                ? `${retained.join(', ')} remain as applied.`
                : 'All configuration sources are selected.'}
            </Text>
            {!choices.template ? (
              <RunRef origin={{ run: runs[resource.applied] }} href="#run" />
            ) : null}
            <Text variant="subtext">
              {included.length > 1
                ? 'Dependents keep their applied app branch runs, pinned builds and install inputs. Only consumed outputs refresh.'
                : 'No other resources are deployed. Dependents keep their previously consumed outputs.'}
            </Text>
          </div>
        </LabeledValue>
        <Text variant="subtext" theme="neutral">
          Unselected changes remain pending. Existing approvals still apply.
        </Text>
        {unselectedDrift.length ? (
          <Banner theme="warn">
            <Text variant="subtext">
              State drift reconcile is not selected for{' '}
              {unselectedDrift.map(({ id }) => id).join(', ')}. Do not silently
              repair it. If the fresh plan cannot preserve that drift, revise
              these selections before approval.
            </Text>
          </Banner>
        ) : null}
        <Expand id="reconcile-draft-checks" heading="Checks before deployment">
          <div className="flex flex-col gap-3 p-2">
            {prerequisites.length ? (
              <Text variant="subtext">
                Check {prerequisites.join(', ')} before starting. They are
                prerequisites, not additional deployments.
              </Text>
            ) : null}
            <Text variant="subtext">
              Plans and policy checks must pass. Dependent plans may need to
              wait for outputs from earlier deployments.
            </Text>
            <Text variant="subtext" theme="neutral">
              This draft is not an executable plan. A successful deployment does
              not establish current cloud state without verification.
            </Text>
          </div>
        </Expand>
      </div>
    </Panel>
  )
}

const AllChangesPanel = ({
  resource,
  includeDependents = false,
  ...props
}: Omit<IPanel, 'resource'> & {
  resource: TResource
  includeDependents?: boolean
}) => {
  const [downstream, setDownstream] = useState(
    includeDependents && scopeFor(resource.id, true).length > 1
  )
  const [phase, setPhase] = useState<
    'scope' | 'generating' | 'ready' | 'approved'
  >('scope')
  const included = scopeFor(resource.id, downstream)
  const includedIds = new Set(included.map(({ id }) => id))
  const changed = included.filter(({ id }) => reconcilePlans[id])
  const prerequisites = [
    ...new Set(
      dependencies
        .filter(([from, to]) => !includedIds.has(from) && includedIds.has(to))
        .map(([from]) => from)
    ),
  ]
  const hasDependents = scopeFor(resource.id, true).length > 1
  useEffect(() => {
    if (phase !== 'generating') return
    // Simulate asynchronous planning; closing or editing scope cancels this preview.
    const timer = window.setTimeout(() => setPhase('ready'), 4000)
    return () => window.clearTimeout(timer)
  }, [phase])
  return (
    <Panel
      {...props}
      size="half"
      heading={
        phase === 'scope' ? `Reconcile ${resource.id}` : 'Reconciliation plan'
      }
      footer={
        <div className="flex flex-wrap items-center justify-between gap-3 w-full">
          {phase !== 'scope' ? (
            <Button onClick={() => setPhase('scope')}>
              {phase === 'generating' ? 'Cancel preview' : 'Edit scope'}
            </Button>
          ) : (
            <Text variant="subtext" theme="neutral">
              Preview before approval
            </Text>
          )}
          {phase !== 'approved' ? (
            <Button
              variant="primary"
              disabled={
                phase === 'generating' || (phase === 'ready' && !changed.length)
              }
              tooltipProps={
                phase === 'ready' && !changed.length
                  ? { tipContent: 'No changes to reconcile in this example.' }
                  : undefined
              }
              onClick={() =>
                setPhase(phase === 'ready' ? 'approved' : 'generating')
              }
            >
              {phase === 'ready'
                ? 'Approve reconcile'
                : phase === 'generating'
                  ? 'Generating plan…'
                  : 'Preview plan'}
            </Button>
          ) : (
            <Text variant="subtext" theme="neutral">
              Demo only · nothing deployed
            </Text>
          )}
        </div>
      }
    >
      <div className="flex flex-col gap-6">
        <LabeledValue label="Starting resource">
          <Text family="mono" weight="strong">
            {resource.id}
          </Text>
        </LabeledValue>
        {phase === 'scope' ? (
          <>
            <Text>
              Bring each included resource to its desired configuration: app
              branch run and pinned build, install inputs, consumed outputs and
              infrastructure state.
            </Text>
            <fieldset className="flex flex-col gap-2">
              <legend>
                <Text weight="strong">Resources to reconcile</Text>
              </legend>
              <RadioInput
                name="all-changes-scope"
                checked={!downstream}
                onChange={() => setDownstream(false)}
                labelProps={{ labelText: 'This resource only' }}
              />
              <RadioInput
                name="all-changes-scope"
                checked={downstream}
                disabled={!hasDependents}
                onChange={() => setDownstream(true)}
                labelProps={{ labelText: 'This resource and all dependents' }}
              />
            </fieldset>
            <LabeledValue
              label={`${included.length} resource${included.length === 1 ? '' : 's'} in scope`}
            >
              <Text family="mono">
                {included.map(({ id }) => id).join(', ')}
              </Text>
            </LabeledValue>
            <Text variant="subtext" theme="neutral">
              Planning can take a few minutes. Nothing applies until you review
              the plan and approve reconciliation. This story simulates the
              wait.
            </Text>
          </>
        ) : phase === 'generating' ? (
          <div
            role="status"
            aria-live="polite"
            className="flex flex-col gap-4 py-6"
          >
            <Loading variant="large" />
            <Text weight="strong">
              Generating plan for {included.length} resource
              {included.length === 1 ? '' : 's'}…
            </Text>
            <Text>
              Checking desired changes, state drift and dependency order.
            </Text>
            <Text variant="subtext" theme="neutral">
              This can take a few minutes. Nothing is being deployed.
            </Text>
          </div>
        ) : phase === 'approved' ? (
          <div role="status" aria-live="polite" className="flex flex-col gap-4">
            <Badge theme="info">Approval recorded · demo</Badge>
            <Text>
              Reconciliation would now start for {included.length} resource
              {included.length === 1 ? '' : 's'} in dependency order. No
              workflows were started in this story.
            </Text>
            <Text variant="subtext" theme="neutral">
              Downstream resources consume the new outputs as upstream work
              completes, under this same approval. No additional approval is
              needed for those downstream steps. Verify state before marking
              resources synced.
            </Text>
          </div>
        ) : (
          <>
            <Banner theme="info">
              <Text variant="subtext">
                Illustrative plan · {changed.length} resource
                {changed.length === 1 ? '' : 's'} with changes,{' '}
                {included.length - changed.length} with no current differences.
                Nothing has deployed.
              </Text>
            </Banner>
            <LabeledValue label="Desired app branch run · main">
              <RunRef origin={{ run: runs.desired }} href="#run" />
            </LabeledValue>
            <Text variant="subtext">
              All applicable changes are included on every resource below,
              including dependents. Builds follow their ACVs.
            </Text>
            <ol
              aria-label="Reconciliation sequence"
              className="flex flex-col gap-5 list-decimal pl-5"
            >
              {included.map((item) => {
                const plan = reconcilePlans[item.id]
                const upstream = dependencies
                  .filter(
                    ([from, to]) => to === item.id && includedIds.has(from)
                  )
                  .map(([from]) => from)
                return (
                  <li key={item.id}>
                    <div className="flex flex-col gap-2 pl-1">
                      <Text family="mono" weight="strong">
                        {item.id}
                      </Text>
                      <Text variant="subtext">
                        {plan?.summary ??
                          (upstream.length
                            ? 'Use outputs produced by this reconciliation. No current differences; deploy if the new outputs require changes.'
                            : 'Already aligned; no deployment needed.')}
                      </Text>
                      {plan ? (
                        <>
                          <Text variant="subtext" theme="neutral">
                            Includes:{' '}
                            {[
                              item.file && 'desired run',
                              item.inputs && 'install inputs',
                              (item.outputs || upstream.length > 0) &&
                                'outputs',
                              item.drift && 'state drift',
                            ]
                              .filter(Boolean)
                              .join(', ')}
                            .
                          </Text>
                          {item.kind === 'Stack' ? (
                            <Banner theme="warn">
                              <Text variant="subtext">
                                Customer must apply the generated template
                                before dependent work. Generation does not apply
                                it.
                              </Text>
                            </Banner>
                          ) : upstream.length ? (
                            <Text variant="subtext" theme="neutral">
                              Use outputs produced by this reconciliation.
                              Values available after {upstream.join(', ')}{' '}
                              {upstream.length === 1 ? 'completes' : 'complete'}
                              .
                            </Text>
                          ) : null}
                          <Expand
                            id={`all-plan-${item.id}`}
                            heading={`Plan changes for ${item.id}`}
                          >
                            <ChangePreview resource={item} category="plan" />
                          </Expand>
                        </>
                      ) : null}
                    </div>
                  </li>
                )
              })}
            </ol>
            {prerequisites.length ? (
              <Text variant="subtext" theme="neutral">
                Prerequisites outside this plan: {prerequisites.join(', ')}.
                Validate them without upgrading them.
              </Text>
            ) : null}
            <Text variant="subtext" theme="neutral">
              One approval covers every resource in this scope, including
              downstream plans that use newly produced outputs. No additional
              approval is needed as those values become available.
            </Text>
          </>
        )}
      </div>
    </Panel>
  )
}

const ReconcilePrototype = ({
  initialView = 'graph',
}: {
  initialView?: string
}) => {
  const [view, setView] = useState(initialView)
  const [search, setSearch] = useState('')
  const [kind, setKind] = useState<string>()
  const { addPanel } = useSurfaces()
  const matches = (resource: TResource) =>
    (!kind || resource.kind === kind) &&
    resource.id.includes(search.toLowerCase())
  const visible = resources.filter(matches)
  const inspect = (resource: TResource) => {
    addPanel(<ResourcePanel resource={resource} />)
  }
  const reconcile = (resource: TResource) => {
    addPanel(<AllChangesPanel resource={resource} includeDependents />)
  }
  const nodes = resources.map((resource) => ({
    id: resource.id,
    type: 'resource',
    position: positions[resource.id],
    style: { opacity: matches(resource) ? 1 : 0.25 },
    data: {
      resource,
      inspect: () => inspect(resource),
      reconcile: () => reconcile(resource),
    },
  }))
  const edges = useMemo(
    () =>
      dependencies.map(([source, target]) => ({
        id: `${source}-${target}`,
        source,
        target,
        type: 'smoothstep',
        markerEnd: { type: MarkerType.ArrowClosed, color: 'var(--foreground)' },
        style: { stroke: 'var(--foreground)', opacity: 0.4 },
      })),
    []
  )
  return (
    <PageSection className="h-full overflow-auto">
      <SectionHeader
        title="Reconcile"
        description="acme-production · Inspect changes, then choose what to sync."
        status={<Badge>Design prototype</Badge>}
      />
      <LabeledValue label="Desired app branch run · main">
        <RunRef origin={{ run: runs.desired }} href="#run" />
      </LabeledValue>
      <div className="flex flex-wrap items-center gap-3">
        <SearchInput
          aria-label="Search resources"
          placeholder="Search resources..."
          value={search}
          onChange={setSearch}
        />
        <RadioFilterDropdown
          id="resource-type"
          label="Type"
          selected={kind}
          onChange={setKind}
          options={['Stack', 'Sandbox', 'Component'].map((value) => ({
            value,
            label: value,
          }))}
        />
        <ToggleButton
          label="Resource view"
          value={view}
          onChange={setView}
          options={[
            { value: 'graph', label: 'Graph' },
            { value: 'list', label: 'List' },
          ]}
        />
        <Text variant="subtext" theme="neutral">
          {visible.length} of {resources.length} resources · Filters only change
          visibility
        </Text>
      </div>
      {view === 'graph' ? (
        <div className="relative h-160 shrink-0 border rounded-md">
          <div className="absolute inset-0">
            <ReactFlowProvider>
              <ReactFlow
                nodes={nodes}
                edges={edges}
                nodeTypes={nodeTypes}
                nodesDraggable={false}
                nodesConnectable={false}
                elementsSelectable={false}
                nodesFocusable={false}
                edgesFocusable={false}
                minZoom={0.25}
                maxZoom={1.5}
              >
                <CanvasControls />
              </ReactFlow>
            </ReactFlowProvider>
          </div>
          {visible.length === 0 ? (
            <div className="absolute top-4 left-4 right-4 bg-background rounded-md p-4">
              <EmptyState
                emptyTitle="No matching resources"
                emptyMessage="Clear the search or type filter to see resources."
                size="sm"
              />
            </div>
          ) : null}
        </div>
      ) : (
        <Table
          data={visible}
          enableSearch={false}
          enableSorting={false}
          emptyStateProps={{
            emptyTitle: 'No matching resources',
            emptyMessage: 'Clear the search or type filter to see resources.',
          }}
          columns={[
            {
              header: 'Resource',
              accessorKey: 'id',
              cell: ({ row }) => (
                <Button variant="ghost" onClick={() => inspect(row.original)}>
                  <Text family="mono">{row.original.id}</Text>
                </Button>
              ),
            },
            {
              header: 'Actions',
              cell: ({ row }) => (
                <div className="flex flex-wrap gap-2">
                  <Button
                    variant="ghost"
                    aria-label={`View changes for ${row.original.id}`}
                    onClick={() => inspect(row.original)}
                  >
                    View changes
                  </Button>
                  <Button
                    aria-label={`Reconcile ${row.original.id}`}
                    onClick={() => reconcile(row.original)}
                  >
                    Reconcile…
                  </Button>
                </div>
              ),
            },
            {
              header: 'Status',
              cell: ({ row }) => <ChangeStatus resource={row.original} />,
            },
            {
              header: 'App branch run',
              cell: ({ row }) => (
                <RunsBehind
                  resource={row.original}
                  onClick={() => inspect(row.original)}
                />
              ),
            },
            {
              header: 'Template changes',
              cell: ({ row }) => (
                <Text variant="subtext">
                  {row.original.file ? 'Changed' : 'Unchanged'}
                </Text>
              ),
            },
            {
              header: 'Install inputs',
              cell: ({ row }) => (
                <Text variant="subtext">
                  {row.original.inputs ? 'Changed' : 'Unchanged'}
                </Text>
              ),
            },
            {
              header: 'Outputs',
              cell: ({ row }) => (
                <Text variant="subtext">
                  {row.original.kind === 'Stack'
                    ? 'Not applicable'
                    : row.original.outputs
                      ? 'Changed'
                      : 'Unchanged'}
                </Text>
              ),
            },
            {
              header: 'State drift',
              cell: ({ row }) => (
                <Text
                  variant="subtext"
                  theme={row.original.drift ? 'warn' : 'neutral'}
                >
                  {row.original.drift
                    ? 'Detected · 09:15 UTC'
                    : row.original.kind === 'Stack'
                      ? 'Not scanned'
                      : row.original.verified
                        ? 'Not detected · 09:15 UTC'
                        : 'No recent scan'}
                </Text>
              ),
            },
            {
              header: 'Depends on',
              cell: ({ row }) => (
                <Text variant="subtext" family="mono">
                  {dependencies
                    .filter(([, to]) => to === row.original.id)
                    .map(([from]) => from)
                    .join(', ') || '—'}
                </Text>
              ),
            },
          ]}
        />
      )}
      <Text variant="subtext" theme="neutral">
        Example data only. Saved changes and observed infrastructure drift are
        separate facts. Older runs alone do not mean drift.
      </Text>
    </PageSection>
  )
}

export const Graph = () => <ReconcilePrototype />
export const List = () => <ReconcilePrototype initialView="list" />
const NotInPrototype = () => (
  <PageSection>
    <EmptyState
      emptyTitle="Not in this prototype"
      emptyMessage="This story renders only the Reconcile page. Open it in the install sidebar."
      variant="404"
      size="sm"
    />
  </PageSection>
)

// Reuse Ladle's MemoryRouter; nesting another router breaks the global surfaces.
export const InstallPage = () => {
  const navigate = useNavigate()
  const didStart = useRef(false)
  useEffect(() => {
    if (didStart.current) return
    didStart.current = true
    navigate(`${installBase}/reconcile`, { replace: true })
  }, [navigate])
  const { pathname } = useLocation()
  return (
    <BreadcrumbProvider>
      <NotificationProvider autoRequestOnLoad={false}>
        <PageSidebarProvider>
          <div className="flex flex-col h-screen">
            <PageLayout>
              <NewInstallHeader
                install={mockInstall}
                orgId="org-mock-001"
                installPath={installBase}
                latestCommit={
                  <RunRef origin={{ run: runs.desired }} href="#run" />
                }
                latestCommitLabel="Desired app branch run"
              />
              <span className="block px-4 md:px-6 pb-4">
                <InstallBranchBanner runsBehind={2} branchName="main" />
              </span>
              <PageContent className="border-t" variant="row">
                <SubNav
                  basePath={installBase}
                  links={installNavLinks}
                  storageKey="subnav:install"
                  sticky
                />
                <div className="flex flex-col flex-1 min-w-0">
                  {pathname === `${installBase}/reconcile` ? (
                    <ReconcilePrototype />
                  ) : (
                    <NotInPrototype />
                  )}
                </div>
              </PageContent>
            </PageLayout>
          </div>
        </PageSidebarProvider>
      </NotificationProvider>
    </BreadcrumbProvider>
  )
}
InstallPage.storyName = 'Install page'
