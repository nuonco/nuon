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
import { Icon, type TIconVariant } from '@/components/common/Icon'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { Loading } from '@/components/common/Loading'
import { BreadcrumbProvider } from '@/providers/breadcrumb-provider'
import { NotificationProvider } from '@/providers/notification-provider'
import { CheckboxFilterDropdown } from '@/components/common/CheckboxFilterDropdown'
import { CheckboxInput } from '@/components/common/form/CheckboxInput'
import { ContextTooltip } from '@/components/common/ContextTooltip'
import { RadioFilterDropdown } from '@/components/common/RadioFilterDropdown'
import { SearchInput } from '@/components/common/SearchInput'
import { Status } from '@/components/common/Status'
import { Table } from '@/components/common/Table'
import { Tabs } from '@/components/common/Tabs'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { ToggleButton } from '@/components/common/ToggleButton'
import { PageSection } from '@/components/layout/PageSection'
import { SectionHeader } from '@/components/layout/SectionHeader'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import { Modal } from '@/components/surfaces/Modal'
import { useSurfaces } from '@/hooks/use-surfaces'
import { useDashboardPreferences } from '@/hooks/use-dashboard-preferences'
import { DashboardPreferencesContext } from '@/providers/dashboard-preferences-provider'
import {
  installBase,
  installNavLinks,
  mockInstall,
  dependencies,
  existingDeployments,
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
type TChangeCategory = keyof typeof syncLabels

type TReconciliation = {
  included: TResource[]
  autoApprove: boolean
  phase:
    | 'stopping'
    | 'blocked'
    | 'planning'
    | 'review'
    | 'applying'
    | 'stopping_reconcile'
    | 'cancelled'
    | 'complete'
  index: number
}

const RunsBehind = ({
  resource,
  onClick,
}: {
  resource: TResource
  onClick?: () => void
}) => {
  const behind = runsBehind(resource)
  // Without a template diff the behind count is not actionable, so hide it.
  if (!resource.file && resource.applied !== 'desired') return null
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

const isSynced = (resource: TResource) =>
  Boolean(resource.verified) &&
  !resource.file &&
  !resource.inputs &&
  !resource.outputs &&
  !resource.drift

type TDriftType = 'template' | 'inputs' | 'outputs' | 'state'

const driftTypesOf = (resource: TResource) =>
  (
    [
      {
        key: 'template',
        label: 'Template',
        theme: 'info',
        has: Boolean(resource.file),
      },
      {
        key: 'inputs',
        label: 'Inputs',
        theme: 'brand',
        has: Boolean(resource.inputs),
      },
      {
        key: 'outputs',
        label: 'Outputs',
        theme: 'default',
        has: resource.kind !== 'Stack' && Boolean(resource.outputs),
      },
      {
        key: 'state',
        label: 'State drift',
        theme: 'warn',
        has: Boolean(resource.drift),
      },
    ] as const satisfies {
      key: TDriftType
      label: string
      theme: 'info' | 'brand' | 'default' | 'warn'
      has: boolean
    }[]
  ).filter(({ has }) => has)

const DriftTiles = ({ resource }: { resource: TResource }) => {
  const types = driftTypesOf(resource)
  if (!types.length) return null
  // Two tiles fit inline; collapse only beyond that so "+1" never hides one.
  const [first, second, ...rest] = types
  return (
    <div className="flex items-center gap-1.5 flex-wrap nodrag nopan">
      <Badge size="xs" theme={first.theme}>
        {first.label}
      </Badge>
      {second ? (
        <Badge size="xs" theme={second.theme}>
          {second.label}
        </Badge>
      ) : null}
      {rest.length ? (
        <ContextTooltip
          title="Also drifted"
          items={rest.map(({ key, label }) => ({ id: key, title: label }))}
        >
          <Badge size="xs" theme="neutral">
            +{rest.length}
          </Badge>
        </ContextTooltip>
      ) : null}
    </div>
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
  busy: boolean
  scope?: 'root' | 'dependent'
}>
const ResourceNode = ({ data }: NodeProps<TResourceNode>) => (
  <Card
    elevation="1"
    className={`w-72 !p-3 !gap-2 pointer-events-auto ${data.scope ? 'ring-2 ring-primary-400' : ''}`}
  >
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
    {data.scope ? (
      <Badge size="xs" theme="brand">
        {data.scope === 'root' ? 'Starts here' : 'Included dependent'}
      </Badge>
    ) : null}
    <DriftTiles resource={data.resource} />
    {data.resource.lifecycle ? (
      <Text variant="label" theme="neutral">
        {data.resource.lifecycle.pre.length +
          data.resource.lifecycle.post.length}{' '}
        lifecycle actions
      </Text>
    ) : null}
    <Text variant="label" theme={data.resource.drift ? 'warn' : 'neutral'}>
      {data.resource.kind === 'Stack'
        ? 'Cloud state unverified · customer applies'
        : data.resource.drift
          ? 'State drift detected · 09:15 UTC'
          : data.resource.verified
            ? 'No drift detected · 09:15 UTC'
            : 'Cloud evidence in details'}
    </Text>
    {!isSynced(data.resource) ? (
      <div className="flex flex-col gap-1 pt-2 nodrag nopan">
        <Text variant="label" theme="neutral">
          {scopeFor(data.resource.id).length > 1
            ? `Includes ${scopeFor(data.resource.id).length - 1} dependents · all drift types`
            : 'All drift types · no dependents'}
        </Text>
        <Button
          className="w-full justify-center"
          aria-label={`Reconcile ${data.resource.id}`}
          onClick={data.reconcile}
          disabled={data.busy}
          tooltipProps={
            data.busy
              ? {
                  tipContent: 'Reconciliation has exclusive deployment access.',
                }
              : undefined
          }
        >
          Reconcile
        </Button>
        <Button
          variant="ghost"
          className="w-full justify-center"
          aria-label={`View changes for ${data.resource.id}`}
          onClick={data.inspect}
        >
          View changes
        </Button>
      </div>
    ) : null}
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
  resources.forEach(({ id }) => graph.setNode(id, { width: 288, height: 352 }))
  dependencies.forEach(([from, to]) => graph.setEdge(from, to))
  dagre.layout(graph)
  return Object.fromEntries(
    resources.map(({ id }) => {
      const { x, y } = graph.node(id)
      return [id, { x: x - 144, y: y - 176 }]
    })
  )
})()

const CanvasControls = ({ root }: { root?: string }) => {
  const { fitView, zoomIn, zoomOut, setViewport } = useReactFlow()
  const width = useStore((state) => state.width)
  const anchor = positions[root ?? 'sandbox']
  const readableViewport = {
    x: width / 2 - anchor.x - 144,
    y: 24 - anchor.y,
    zoom: 1,
  }
  useEffect(() => {
    if (!width) return
    if (root) {
      fitView({
        nodes: scopeFor(root).map(({ id }) => ({ id })),
        padding: 0.15,
        minZoom: 0.55,
        maxZoom: 1,
      })
      return
    }
    setViewport({
      x: width / 2 - positions.sandbox.x - 144,
      y: 24 - positions.sandbox.y,
      zoom: 1,
    })
  }, [width, root, fitView, setViewport])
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
  category: TChangeCategory | 'plan'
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
          ? 'This scan is a snapshot, not a live guarantee. Reconciliation includes state drift repairs against the desired configuration. A fresh plan and post-deployment verification are still required.'
          : category === 'plan'
            ? 'This plan uses available upstream outputs. Dependent plans are generated after this resource finishes.'
            : 'This comparison is not an infrastructure deployment plan.'}
      </Text>
    </div>
  )
}

const ResourcePanel = ({
  resource,
  onReconcile,
  busy,
  ...props
}: Omit<IPanel, 'resource'> & {
  resource: TResource
  onReconcile: () => void
  busy: boolean
}) => {
  const hasChanges = {
    template: Boolean(resource.file),
    inputs: Boolean(resource.inputs),
    outputs: resource.kind !== 'Stack' && Boolean(resource.outputs),
    state: Boolean(resource.drift),
  }
  const changeKeys = (Object.keys(hasChanges) as TChangeCategory[]).filter(
    (key) => hasChanges[key]
  )
  return (
    <Panel
      {...props}
      size="half"
      heading={`${resource.id} · Changes`}
      footer={
        !isSynced(resource) ? (
          <div className="flex items-center justify-between gap-4 w-full">
            <Text variant="subtext" theme="neutral">
              Reconcile includes all dependent resources
            </Text>
            <Button
              variant="primary"
              disabled={busy}
              tooltipProps={
                busy
                  ? {
                      tipContent:
                        'Reconciliation has exclusive deployment access.',
                    }
                  : undefined
              }
              onClick={onReconcile}
            >
              Reconcile
            </Button>
          </div>
        ) : undefined
      }
    >
      <div className="flex flex-col gap-6">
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
          {resource.file || resource.applied === 'desired' ? (
            <LabeledValue label="Runs behind">
              <RunsBehind resource={resource} />
            </LabeledValue>
          ) : null}
        </div>
        {changeKeys.length ? (
          <>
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
                  ...(hasChanges.template
                    ? {
                        template: (
                          <ChangePreview
                            resource={resource}
                            category="template"
                          />
                        ),
                      }
                    : {}),
                  ...(hasChanges.inputs
                    ? {
                        inputs: (
                          <ChangePreview
                            resource={resource}
                            category="inputs"
                          />
                        ),
                      }
                    : {}),
                  ...(hasChanges.outputs
                    ? {
                        outputs: (
                          <ChangePreview
                            resource={resource}
                            category="outputs"
                          />
                        ),
                      }
                    : {}),
                  ...(hasChanges.state
                    ? {
                        state: (
                          <ChangePreview resource={resource} category="state" />
                        ),
                      }
                    : {}),
                }}
              />
            </section>
          </>
        ) : (
          <Text variant="subtext" theme="neutral">
            No changes to reconcile for this resource.
          </Text>
        )}
        {!isSynced(resource) ? (
          <Text variant="subtext" theme="neutral">
            All drift types will be reconciled for {resource.id} and every
            dependent. For individual resource operations, use the Resources
            page.
          </Text>
        ) : null}
      </div>
    </Panel>
  )
}

const ReconcileReview = ({
  resource,
  deployments,
  onStart,
  onClose,
}: {
  resource: TResource
  deployments: typeof existingDeployments
  onStart: (included: TResource[], autoApprove: boolean) => void
  onClose: () => void
}) => {
  const [autoApprove, setAutoApprove] = useState(false)
  const [step, setStep] = useState<'review' | 'checking' | 'confirm'>('review')
  const headingRef = useRef<HTMLElement>(null)
  const bodyRef = useRef<HTMLDivElement>(null)
  const included = useMemo(() => scopeFor(resource.id), [resource.id])
  useEffect(() => {
    if (bodyRef.current) bodyRef.current.scrollTop = 0
    if (window.matchMedia('(max-width: 1279px)').matches) {
      headingRef.current?.scrollIntoView({ block: 'start' })
    }
  }, [step])
  useEffect(() => {
    if (step !== 'checking') return
    // Simulate fetching active deployments only after the user proceeds.
    const timer = window.setTimeout(() => {
      if (deployments.length) setStep('confirm')
      else onStart(included, autoApprove)
    }, 900)
    return () => window.clearTimeout(timer)
  }, [step, deployments, included, autoApprove, onStart])
  return (
    <Card
      className="!p-4 !gap-4 min-w-0 h-200"
      role="region"
      aria-label="Reconciliation review"
    >
      <header
        ref={headingRef}
        className="flex items-center justify-between gap-3 scroll-mt-20"
      >
        <div className="flex flex-col gap-1">
          <Text variant="h3" weight="strong">
            {step === 'confirm'
              ? 'Cancel existing deployments?'
              : `Reconcile ${resource.id}`}
          </Text>
          <Text variant="subtext" theme="neutral">
            {included.length} resource{included.length === 1 ? '' : 's'} · all
            drift types
          </Text>
        </div>
        <Button
          variant="ghost"
          aria-label="Close reconciliation review"
          onClick={onClose}
        >
          <Icon variant="XIcon" />
        </Button>
      </header>
      <div
        ref={bodyRef}
        className="flex flex-col gap-4 overflow-y-auto min-h-0 flex-1"
      >
        {step === 'review' ? (
          <>
            <Tabs
              naturalHeight
              tabLabels={{ sequence: 'What will run', drift: 'Drift' }}
              tabs={{
                sequence: (
                  <div className="flex flex-col gap-3 pt-4">
                    <Text variant="subtext" theme="neutral">
                      Plans are generated during execution using fresh upstream
                      outputs.
                    </Text>
                    {included.some((item) => item.lifecycle?.pre.length) ? (
                      <Banner theme="warn" className="!p-3">
                        <Text variant="subtext">
                          Pre-deploy actions run before plan review and can have
                          side effects.
                        </Text>
                      </Banner>
                    ) : null}
                    {included.map((item, index) => {
                      const hooks =
                        (item.lifecycle?.pre.length ?? 0) +
                        (item.lifecycle?.post.length ?? 0)
                      const steps: {
                        label: string
                        icon: TIconVariant
                        action?: boolean
                      }[] = [
                        ...(item.lifecycle?.pre ?? []).map((name) => ({
                          label: `Pre-deploy · ${name}`,
                          icon: 'TerminalWindowIcon' as const,
                          action: true,
                        })),
                        {
                          label: 'Generate deployment plan',
                          icon: 'FileTextIcon',
                        },
                        {
                          label: autoApprove
                            ? 'Automatically approve plan'
                            : 'Review and approve plan',
                          icon: 'CheckCircleIcon',
                        },
                        {
                          label:
                            item.kind === 'Sandbox'
                              ? 'Apply sandbox provisioning'
                              : 'Apply deployment',
                          icon: 'CloudArrowUpIcon',
                        },
                        ...(item.lifecycle?.post ?? []).map((name) => ({
                          label: `Post-deploy · ${name}`,
                          icon: 'TerminalWindowIcon' as const,
                          action: true,
                        })),
                      ]
                      return (
                        <Expand
                          key={item.id}
                          id={`sequence-${item.id}`}
                          isOpen={index === 0}
                          className="border rounded-md bg-elevation-1"
                          headerClassName="!p-3"
                          heading={
                            <span className="flex items-center gap-3 text-left min-w-0">
                              <Badge>{index + 1}</Badge>
                              <span className="flex flex-col gap-1">
                                <Text weight="strong" family="mono">
                                  {item.id}
                                </Text>
                                <Text variant="subtext" theme="neutral">
                                  {hooks ? `${hooks} lifecycle actions · ` : ''}
                                  Plan ·{' '}
                                  {autoApprove ? 'auto-approve' : 'approve'} ·
                                  deploy
                                </Text>
                              </span>
                            </span>
                          }
                        >
                          <ol
                            aria-label={`Steps for ${item.id}`}
                            className="flex flex-col gap-3 mx-4 mb-3 pl-4 border-l"
                          >
                            {steps.map((entry, stepIndex) => (
                              <li
                                key={stepIndex}
                                className="flex items-start gap-3"
                              >
                                <Icon
                                  variant={entry.icon}
                                  className="shrink-0 mt-1"
                                />
                                <Text
                                  variant="subtext"
                                  className="break-words min-w-0"
                                >
                                  {entry.label}
                                </Text>
                                {entry.action ? (
                                  <Badge size="xs">Action</Badge>
                                ) : null}
                              </li>
                            ))}
                          </ol>
                        </Expand>
                      )
                    })}
                    <Text variant="label" theme="neutral">
                      Example configured actions. This sequence is not a
                      precomputed infrastructure plan.
                    </Text>
                  </div>
                ),
                drift: (
                  <div className="flex flex-col gap-4 pt-4">
                    <Text variant="subtext" theme="neutral">
                      Detected changes across {included.length} included
                      resources. Outputs may change during execution.
                    </Text>
                    {included.map((item, index) => (
                      <Expand
                        key={item.id}
                        id={`drift-${item.id}`}
                        isOpen={index === 0}
                        interactiveHeading
                        headerToggle
                        toggleLabel={`View drift for ${item.id}`}
                        className="border rounded-md"
                        headerClassName="!p-4"
                        heading={
                          <span className="flex flex-wrap items-center gap-3">
                            <Text family="mono" weight="strong">
                              {item.id}
                            </Text>
                            <DriftTiles resource={item} />
                            {!driftTypesOf(item).length ? (
                              <Badge size="xs">No detected changes</Badge>
                            ) : null}
                          </span>
                        }
                      >
                        <div className="flex flex-col gap-4 p-4 min-w-0">
                          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                            <LabeledValue label="Desired app branch run">
                              <RunRef
                                origin={{ run: runs.desired }}
                                href="#run"
                              />
                            </LabeledValue>
                            <LabeledValue label="Last applied">
                              <RunRef
                                origin={{ run: runs[item.applied] }}
                                href="#run"
                              />
                            </LabeledValue>
                          </div>
                          {item.file ? <RunsBehind resource={item} /> : null}
                          {driftTypesOf(item).length ? (
                            <Tabs
                              naturalHeight
                              tabControlsClassName="overflow-x-auto"
                              tabs={Object.fromEntries(
                                driftTypesOf(item).map(({ key }) => [
                                  key,
                                  <ChangePreview
                                    key={key}
                                    resource={item}
                                    category={key}
                                  />,
                                ])
                              )}
                              tabLabels={{
                                template: 'Template',
                                inputs: 'Inputs',
                                outputs: 'Outputs',
                                state: 'State drift',
                              }}
                            />
                          ) : (
                            <Text variant="subtext" theme="neutral">
                              No pending changes in this snapshot. This resource
                              is still included to consume refreshed upstream
                              outputs.
                            </Text>
                          )}
                        </div>
                      </Expand>
                    ))}
                  </div>
                ),
              }}
            />
          </>
        ) : step === 'checking' ? (
          <div role="status" className="flex items-center gap-3">
            <Loading />
            <Text>Checking for existing deployments on this install…</Text>
          </div>
        ) : null}
        {step === 'confirm' ? (
          <>
            <Text>
              These deployments must stop before reconciling{' '}
              {included.map(({ id }) => id).join(', ')}.
            </Text>
            <Text weight="strong">
              Cancel {deployments.length} existing deployments on this install
            </Text>
            <ul
              aria-label="Deployments to cancel"
              className="flex flex-col gap-4"
            >
              {deployments.map((deployment) => (
                <li
                  key={deployment.resource}
                  className="flex flex-wrap items-center justify-between gap-2"
                >
                  <div className="flex flex-col gap-1">
                    <Text weight="strong">{deployment.operation}</Text>
                    {!included.some(({ id }) => id === deployment.resource) ? (
                      <Text variant="subtext" theme="neutral">
                        Outside the reconcile scope · still cancelled
                      </Text>
                    ) : null}
                  </div>
                  <Status status={deployment.status} />
                </li>
              ))}
            </ul>
            <Banner theme="warn">
              <Text variant="subtext">
                Cancellation does not roll back completed changes and may leave
                partially applied resources. Reconciliation starts only after
                these deployments have stopped.
              </Text>
            </Banner>
            <Text variant="subtext" theme="neutral">
              Competing deployments, retries, approvals, and runbooks cannot run
              during reconciliation.{' '}
              {autoApprove
                ? 'All plans in this scope are pre-approved.'
                : 'Review each resource’s plan when its dependencies are ready.'}
            </Text>
          </>
        ) : null}
      </div>
      {step === 'review' ? (
        <div className="flex flex-col gap-2 border-t pt-4 shrink-0">
          <CheckboxInput
            checked={autoApprove}
            onChange={(event) => setAutoApprove(event.target.checked)}
            labelProps={{ labelText: 'Pre-approve all plans' }}
          />
          <Text variant="subtext" theme="neutral">
            Includes future plans using new upstream outputs, without individual
            review.
          </Text>
        </div>
      ) : null}
      <footer className="border-t pt-4 flex flex-wrap items-center justify-between gap-3">
        <Text variant="subtext" theme="neutral">
          Simulation only
        </Text>
        <div className="flex flex-wrap items-center gap-3">
          {step !== 'review' ? (
            <Button onClick={() => setStep('review')}>Back</Button>
          ) : null}
          <Button
            variant={step === 'confirm' ? 'danger' : 'primary'}
            disabled={step === 'checking'}
            onClick={() =>
              step === 'confirm'
                ? onStart(included, autoApprove)
                : setStep('checking')
            }
          >
            {step === 'checking'
              ? 'Checking deployments…'
              : step === 'confirm'
                ? 'Cancel deployments and reconcile'
                : 'Reconcile'}
          </Button>
        </div>
      </footer>
    </Card>
  )
}

const ReconcilePrototype = ({
  initialView = 'graph',
  cancellationBlocked = false,
  hasExistingDeployments = true,
}: {
  initialView?: string
  cancellationBlocked?: boolean
  hasExistingDeployments?: boolean
}) => {
  const [view, setView] = useState(initialView)
  const [search, setSearch] = useState('')
  const [kind, setKind] = useState<string>()
  const [driftType, setDriftType] = useState<TDriftType>()
  const [selectedLabels, setSelectedLabels] = useState<Set<string>>(new Set())
  const [operation, setOperation] = useState<TReconciliation>()
  const [reviewRoot, setReviewRoot] = useState<TResource>()
  const reviewScope = reviewRoot
    ? scopeFor(reviewRoot.id).map(({ id }) => id)
    : []
  const [deployments, setDeployments] = useState(
    hasExistingDeployments ? existingDeployments : []
  )
  const { addPanel, clearPanels, addModal, removeModal } = useSurfaces()
  const busy =
    !!operation && !['cancelled', 'complete'].includes(operation.phase)
  const busyRef = useRef(false)
  const current = operation?.included[operation.index]
  useEffect(() => {
    if (
      !operation ||
      !['stopping', 'planning', 'applying', 'stopping_reconcile'].includes(
        operation.phase
      )
    )
      return
    const timer = window.setTimeout(() => {
      if (operation.phase === 'stopping') {
        if (!cancellationBlocked) setDeployments([])
        setOperation({
          ...operation,
          phase: cancellationBlocked ? 'blocked' : 'planning',
        })
      } else if (operation.phase === 'stopping_reconcile') {
        busyRef.current = false
        setOperation({ ...operation, phase: 'cancelled' })
      } else if (operation.phase === 'planning' && reconcilePlans[current.id]) {
        setOperation({
          ...operation,
          phase: operation.autoApprove ? 'applying' : 'review',
        })
      } else {
        const index = operation.index + 1
        const complete = index === operation.included.length
        if (complete) busyRef.current = false
        setOperation({
          ...operation,
          index,
          phase: complete ? 'complete' : 'planning',
        })
      }
    }, 3000)
    return () => window.clearTimeout(timer)
  }, [operation, current, cancellationBlocked])
  const start = (included: TResource[], autoApprove: boolean) => {
    if (busyRef.current) return
    busyRef.current = true
    clearPanels()
    setReviewRoot(undefined)
    setOperation({
      included,
      autoApprove,
      index: 0,
      phase: deployments.length ? 'stopping' : 'planning',
    })
  }
  const labelOptions = [
    ...new Set(resources.flatMap(({ labels }) => labels ?? [])),
  ]
    .sort()
    .map((label) => ({ value: label, label }))
  const matches = (resource: TResource) =>
    (!kind || resource.kind === kind) &&
    (!driftType ||
      driftTypesOf(resource).some(({ key }) => key === driftType)) &&
    (selectedLabels.size === 0 ||
      resource.labels?.some((label) => selectedLabels.has(label))) &&
    resource.id.includes(search.toLowerCase())
  const visible = resources.filter(matches)
  const inspect = (resource: TResource) => {
    addPanel(
      <ResourcePanel
        resource={resource}
        busy={busy}
        onReconcile={() => reconcile(resource)}
      />
    )
  }
  const reconcile = (resource: TResource) => {
    if (busyRef.current) return
    clearPanels()
    setReviewRoot(resource)
  }
  const approveAll = () => {
    const modalId = addModal(
      <Modal
        heading="Approve all plans?"
        primaryActionTrigger={{
          children: 'Approve all',
          variant: 'primary',
          onClick: () => {
            removeModal(modalId)
            setOperation((active) =>
              active &&
              ['planning', 'review', 'applying'].includes(active.phase)
                ? {
                    ...active,
                    autoApprove: true,
                    phase:
                      active.phase === 'review' ? 'applying' : active.phase,
                  }
                : active
            )
          },
        }}
      >
        <Text>
          Approve the waiting plan and all plans generated later in this
          reconciliation. Later plans may use outputs that are not available
          yet. They will apply without another review.
        </Text>
        <LabeledValue label="Reconciliation scope">
          <Text family="mono">
            {operation.included.map(({ id }) => id).join(', ')}
          </Text>
        </LabeledValue>
        <Text variant="subtext" theme="neutral">
          Planning and dependency waits still run. This does not approve
          unrelated deployments or future reconciliations. Simulation only.
        </Text>
      </Modal>
    )
  }
  const nodes = resources.map((resource) => ({
    id: resource.id,
    type: 'resource',
    position: positions[resource.id],
    style: {
      opacity:
        matches(resource) && (!reviewRoot || reviewScope.includes(resource.id))
          ? 1
          : 0.25,
    },
    data: {
      resource,
      busy,
      scope: reviewScope.includes(resource.id)
        ? resource.id === reviewRoot?.id
          ? 'root'
          : 'dependent'
        : undefined,
      inspect: () => inspect(resource),
      reconcile: () => reconcile(resource),
    },
  }))
  const edges = dependencies.map(([source, target]) => {
    const included =
      reviewScope.includes(source) && reviewScope.includes(target)
    const color = included ? 'var(--color-primary-400)' : 'var(--foreground)'
    return {
      id: `${source}-${target}`,
      source,
      target,
      type: 'smoothstep',
      markerEnd: { type: MarkerType.ArrowClosed, color },
      style: { stroke: color, opacity: included ? 1 : reviewRoot ? 0.15 : 0.4 },
    }
  })
  return (
    <PageSection className="h-full overflow-auto">
      <SectionHeader
        title="Reconcile"
        description="Reconcile all starts at sandbox and includes every dependent resource."
        status={<Badge>Design prototype</Badge>}
        actions={
          <Button
            variant={busy || reviewRoot ? 'secondary' : 'primary'}
            disabled={busy}
            tooltipProps={
              busy
                ? {
                    tipContent:
                      'Reconciliation has exclusive deployment access.',
                  }
                : undefined
            }
            onClick={() =>
              reconcile(resources.find(({ id }) => id === 'sandbox')!)
            }
          >
            Reconcile all
          </Button>
        }
      />
      <Text variant="subtext" theme="neutral">
        Reconcile a resource to update it and all its dependents to desired
        state, including configured lifecycle actions. Review what will run
        before starting. Filters do not limit reconciliation scope.
      </Text>
      <LabeledValue label="Desired app branch run · main">
        <RunRef origin={{ run: runs.desired }} href="#run" />
      </LabeledValue>
      {operation ? (
        <Card aria-label="Reconciliation progress">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <Text weight="strong">
              {operation.phase === 'stopping'
                ? 'Stopping existing deployments'
                : operation.phase === 'blocked'
                  ? 'Reconciliation blocked'
                  : operation.phase === 'complete'
                    ? 'Reconciliation completed · demo'
                    : operation.phase === 'cancelled'
                      ? 'Reconciliation stopped · demo'
                      : operation.phase === 'stopping_reconcile'
                        ? 'Stopping reconciliation'
                        : 'Reconciliation in progress'}
            </Text>
            {['planning', 'review', 'applying'].includes(operation.phase) ? (
              <div className="flex flex-wrap items-center gap-3">
                {operation.autoApprove ? (
                  <Badge theme="info">All plans pre-approved</Badge>
                ) : (
                  <Button onClick={approveAll}>Approve all</Button>
                )}
                <Button
                  onClick={() => {
                    clearPanels()
                    setOperation({ ...operation, phase: 'stopping_reconcile' })
                  }}
                >
                  Stop reconciliation
                </Button>
              </div>
            ) : null}
          </div>
          {['stopping', 'blocked'].includes(operation.phase) ? (
            <>
              <Text variant="subtext">
                Deployment access is reserved for reconciliation. No new
                deployments, retries or approvals can start competing work.
              </Text>
              <ul
                aria-label="Cancellation progress"
                className="flex flex-col gap-3"
              >
                {deployments.map((deployment) => (
                  <li
                    key={deployment.resource}
                    className="flex flex-wrap justify-between gap-2"
                  >
                    <Text>{deployment.operation}</Text>
                    <Status
                      status={
                        operation.phase === 'blocked' &&
                        deployment.resource !== 'api'
                          ? 'cancelled'
                          : 'pending'
                      }
                    >
                      {deployment.resource === 'api'
                        ? 'Waiting for execution to stop'
                        : operation.phase === 'blocked'
                          ? 'Cancelled'
                          : 'Cancelling'}
                    </Status>
                  </li>
                ))}
              </ul>
              {operation.phase === 'blocked' ? (
                <Banner theme="warn">
                  <Text variant="subtext">
                    The API deployment has not stopped. Reconciliation has not
                    started, and deployment access remains reserved. Resolve the
                    ongoing execution before continuing.
                  </Text>
                </Banner>
              ) : (
                <Text variant="subtext" theme="neutral">
                  Cancellation requested is not cancellation completed. Waiting
                  for all existing deployment work to stop before planning.
                </Text>
              )}
            </>
          ) : ['complete', 'cancelled'].includes(operation.phase) ? (
            <>
              <Text>
                No deployment work remains active in this simulation. Deployment
                access is released.
              </Text>
              <Text variant="subtext" theme="neutral">
                {operation.phase === 'cancelled'
                  ? 'Completed changes are not rolled back; unprocessed resources can still have drift.'
                  : 'Completion is not proof of current cloud state; drift may still remain.'}{' '}
                Example graph facts are unchanged. No real work was performed.
              </Text>
            </>
          ) : operation.phase === 'stopping_reconcile' ? (
            <>
              <Loading />
              <Text>
                Waiting for active deployment work to stop. No further resources
                will start; deployment access remains reserved until execution
                settles.
              </Text>
            </>
          ) : (
            <>
              <Text variant="subtext" theme="neutral">
                Existing deployments have stopped. Plans are generated in
                sequence, using outputs from completed upstream resources.
                {operation.autoApprove
                  ? ' All plans in this scope are authorized to apply without individual review.'
                  : ''}
              </Text>
              <div className="grid grid-cols-1 lg:grid-cols-3 gap-6">
                <ol
                  aria-label="Reconciliation sequence"
                  className="flex flex-col gap-3 list-decimal pl-5"
                >
                  {operation.included.map((item, index) => (
                    <li key={item.id}>
                      <div className="flex flex-wrap justify-between gap-2">
                        <Text
                          family="mono"
                          weight={
                            index === operation.index ? 'strong' : undefined
                          }
                        >
                          {item.id}
                        </Text>
                        <Status
                          status={
                            index < operation.index
                              ? 'success'
                              : index > operation.index
                                ? 'pending'
                                : operation.phase === 'review'
                                  ? 'pending_approval'
                                  : 'running'
                          }
                        >
                          {index < operation.index
                            ? reconcilePlans[item.id]
                              ? 'Applied'
                              : 'No changes'
                            : index > operation.index
                              ? 'Waiting · plan not generated'
                              : operation.phase === 'planning'
                                ? 'Generating plan…'
                                : operation.phase === 'review'
                                  ? 'Awaiting approval'
                                  : 'Applying…'}
                        </Status>
                      </div>
                    </li>
                  ))}
                </ol>
                {operation.phase === 'planning' ? (
                  <Text variant="subtext" className="lg:col-span-2">
                    Generating the plan for {current.id}. This can take a few
                    minutes; no changes are applying yet.
                  </Text>
                ) : operation.phase === 'review' ? (
                  <section
                    aria-label={`Plan for ${current.id}`}
                    className="flex flex-col gap-4 min-w-0 lg:col-span-2"
                  >
                    <Text weight="strong">Review plan · {current.id}</Text>
                    <Text>{reconcilePlans[current.id]?.summary}</Text>
                    <ChangePreview resource={current} category="plan" />
                    <div>
                      <Button
                        variant="primary"
                        onClick={() =>
                          setOperation({ ...operation, phase: 'applying' })
                        }
                      >
                        Approve and deploy {current.id}
                      </Button>
                    </div>
                  </section>
                ) : (
                  <Text variant="subtext" className="lg:col-span-2">
                    Applying {current.id}. Dependent plans wait for this
                    deployment and its outputs.
                  </Text>
                )}
              </div>
            </>
          )}
          <Text variant="label" theme="neutral">
            Illustrative lifecycle only · simulated plans and execution
          </Text>
        </Card>
      ) : null}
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
          options={['Sandbox', 'Component'].map((value) => ({
            value,
            label: value,
          }))}
        />
        <RadioFilterDropdown
          id="drift-type"
          label="Drift type"
          selected={driftType ?? 'all'}
          onChange={(value) =>
            setDriftType(value === 'all' ? undefined : (value as TDriftType))
          }
          options={[
            { value: 'all', label: 'All' },
            { value: 'template', label: 'Template' },
            { value: 'inputs', label: 'Inputs' },
            { value: 'outputs', label: 'Outputs' },
            { value: 'state', label: 'State drift' },
          ]}
        />
        <CheckboxFilterDropdown
          id="resource-labels"
          label="Labels"
          options={labelOptions}
          selected={selectedLabels}
          onChange={setSelectedLabels}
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
      <div
        className={`grid gap-4 min-w-0 ${reviewRoot ? 'xl:grid-cols-2' : ''}`}
      >
        <div className="min-w-0 overflow-x-auto">
          {view === 'graph' ? (
            <div
              className={`relative shrink-0 border rounded-md ${reviewRoot ? 'h-200' : 'h-160'}`}
            >
              {reviewRoot ? (
                <div className="absolute top-4 left-4 right-4 flex flex-wrap items-center gap-2">
                  <Badge theme="brand">{reviewScope.length} included</Badge>
                  <Text variant="subtext" theme="neutral">
                    {resources.length - reviewScope.length} outside scope ·
                    unchanged
                  </Text>
                </div>
              ) : null}
              <div className={`absolute inset-0 ${reviewRoot ? 'top-16' : ''}`}>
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
                    <CanvasControls root={reviewRoot?.id} />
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
                emptyMessage:
                  'Clear the search or type filter to see resources.',
              }}
              columns={[
                {
                  header: 'Resource',
                  accessorKey: 'id',
                  cell: ({ row }) => (
                    <Button
                      variant="ghost"
                      onClick={() => inspect(row.original)}
                    >
                      <Text family="mono">{row.original.id}</Text>
                    </Button>
                  ),
                },
                {
                  header: 'Actions',
                  cell: ({ row }) =>
                    isSynced(row.original) ? null : (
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
                          disabled={busy}
                          tooltipProps={
                            busy
                              ? {
                                  tipContent:
                                    'Reconciliation has exclusive deployment access.',
                                }
                              : undefined
                          }
                        >
                          Reconcile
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
        </div>
        {reviewRoot ? (
          <div className="min-w-0 order-first xl:order-last scroll-mt-20">
            <ReconcileReview
              key={reviewRoot.id}
              resource={reviewRoot}
              deployments={deployments}
              onStart={start}
              onClose={() => setReviewRoot(undefined)}
            />
          </div>
        ) : null}
      </div>
      <Text variant="subtext" theme="neutral">
        Example data only. Saved changes and observed infrastructure drift are
        separate facts. Older runs alone do not mean drift.
      </Text>
    </PageSection>
  )
}

export const Graph = () => <ReconcilePrototype />
export const List = () => <ReconcilePrototype initialView="list" />
export const CancellationBlocked = () => (
  <ReconcilePrototype cancellationBlocked />
)
export const NoExistingDeployments = () => (
  <ReconcilePrototype hasExistingDeployments={false} />
)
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
