import { useEffect, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { DateTime } from 'luxon'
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
import { Input } from '@/components/common/form/Input'
import { RadioInput } from '@/components/common/form/RadioInput'
import { Textarea } from '@/components/common/form/Textarea'
import { Icon, type TIconVariant } from '@/components/common/Icon'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { Loading } from '@/components/common/Loading'
import { BreadcrumbProvider } from '@/providers/breadcrumb-provider'
import { NotificationProvider } from '@/providers/notification-provider'
import { CheckboxFilterDropdown } from '@/components/common/CheckboxFilterDropdown'
import { ContextTooltip } from '@/components/common/ContextTooltip'
import { RadioFilterDropdown } from '@/components/common/RadioFilterDropdown'
import { SearchInput } from '@/components/common/SearchInput'
import { Status } from '@/components/common/Status'
import { Tabs } from '@/components/common/Tabs'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { Tooltip } from '@/components/common/Tooltip'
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
  actionOnlyRunbooks,
  existingDeployments,
  keepsDrifting,
  policyDenials,
  outputDependencies,
  pinnedInputs,
  resources,
  reconcilePlans,
  runs,
  runsBehind,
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

type TFreeze = { note: string; until?: string }
const exampleFreeze: Record<string, TFreeze> = {
  database: {
    note: 'Waiting for the customer maintenance window. The RDS upgrade needs downtime.',
    until: '2026-12-14',
  },
}
const freezeUntil = (freeze: TFreeze) =>
  freeze.until
    ? ` until ${DateTime.fromISO(freeze.until).toFormat('LLL d')}`
    : ''

type TPlanTarget = { run: 'desired' | 'next'; inputRevision: number }
const initialTarget: TPlanTarget = {
  run: 'desired',
  inputRevision: pinnedInputs,
}

type TReconciliation = {
  included: TResource[]
  autoApprove: boolean
  target: TPlanTarget
  phase:
    | 'planning'
    | 'review'
    | 'applying'
    | 'stopping_reconcile'
    | 'cancelled'
    | 'complete'
    | 'failed'
  index: number
}

const RunsBehind = ({ resource }: { resource: TResource }) => {
  const behind = runsBehind(resource)
  // Without a template diff the behind count is not actionable, so hide it.
  if (!resource.file && resource.applied !== 'desired') return null
  return behind ? (
    <Link href="#run">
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

const stageOf: Record<string, number> = {}
for (const { id } of resources) {
  stageOf[id] =
    1 +
    Math.max(
      0,
      ...dependencies
        .filter(([, child]) => child === id)
        .map(([parent]) => stageOf[parent])
    )
}
const stageScope = (stage: number) =>
  resources.filter(({ id }) => stageOf[id] >= stage)

const ChangePreview = ({
  resource,
  category,
  refreshedOutputs = [],
  target = initialTarget,
}: {
  resource: TResource
  category: TChangeCategory | 'plan'
  refreshedOutputs?: string[][]
  target?: TPlanTarget
}) => {
  const preferences = useDashboardPreferences()
  const [diffWrap, setDiffWrap] = useState<'scroll' | 'wrap'>('wrap')
  const plan = reconcilePlans[resource.id]
  let planned = plan?.after ?? ''
  if (resource.id === 'database' && target.run === 'next') {
    planned = planned.replace(
      'allocated_storage = 200',
      'allocated_storage = 250'
    )
  }
  if (resource.id === 'sandbox' && target.inputRevision > pinnedInputs) {
    planned = planned.replace(
      'availability_zones = 3',
      'availability_zones = 4'
    )
  }
  const content =
    category === 'template'
      ? resource.file
      : category === 'plan'
        ? plan && {
            before: plan.before,
            after:
              planned +
              refreshedOutputs
                .map(
                  ([parent, , output]) =>
                    `${parent}.${output.replaceAll(' ', '_')} = "${parent}-after-reconcile"\n`
                )
                .join(''),
          }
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
            ? 'This plan uses the outputs available when it was prepared. Dependent plans can change after this resource finishes.'
            : 'This comparison is not an infrastructure deployment plan.'}
      </Text>
    </div>
  )
}

const ResourcePanel = ({
  resource,
  ...props
}: Omit<IPanel, 'resource'> & {
  resource: TResource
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
    <Panel {...props} size="half" heading={`${resource.id} · Changes`}>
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
          <LabeledValue label="Depends on">
            <Text family="mono">
              {dependencies
                .filter(([, child]) => child === resource.id)
                .map(([parent]) => parent)
                .join(', ') || 'Nothing'}
            </Text>
          </LabeledValue>
          <LabeledValue label="Dependents">
            <Text family="mono">
              {dependencies
                .filter(([parent]) => parent === resource.id)
                .map(([, child]) => child)
                .join(', ') || 'None'}
            </Text>
          </LabeledValue>
          {resource.file || resource.applied === 'desired' ? (
            <LabeledValue label="Runs behind">
              <RunsBehind resource={resource} />
            </LabeledValue>
          ) : null}
        </div>
        {changeKeys.length ? (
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
                        <ChangePreview resource={resource} category="inputs" />
                      ),
                    }
                  : {}),
                ...(hasChanges.outputs
                  ? {
                      outputs: (
                        <ChangePreview resource={resource} category="outputs" />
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
        ) : (
          <Text variant="subtext" theme="neutral">
            No changes to reconcile for this resource.
          </Text>
        )}
        <Text variant="subtext" theme="neutral">
          Reconcile from this resource’s stage on the Reconcile page. For
          individual resource operations, use the Resources page.
        </Text>
      </div>
    </Panel>
  )
}

const driftingOutputParents = (id: string, included: TResource[]) =>
  outputDependencies.filter(
    ([parent, child]) =>
      child === id &&
      included.some((item) => item.id === parent && !isSynced(item))
  )

const mayChangeReason = (id: string, frozen: Record<string, TFreeze>) => {
  const parents = driftingOutputParents(id, resources)
  const uses = parents
    .map(([parent, , output]) => `${output} from ${parent}`)
    .join(' and ')
  const frozenParent = parents.find(([parent]) => frozen[parent])
  if (frozenParent) {
    const [parent] = frozenParent
    return `Uses the ${uses}. ${parent} is frozen${freezeUntil(frozen[parent])}: ${frozen[parent].note} This plan uses ${parent}’s current outputs and can change after ${parent} is reconciled.`
  }
  return `Uses the ${uses}. ${
    parents.length === 1 ? 'That resource hasn’t' : 'Those resources haven’t'
  } been reconciled yet, so this plan is refreshed if the output changes.`
}

const ReconcileReview = ({
  stage,
  target,
  frozen,
  onStart,
  onClose,
}: {
  stage: number
  target: TPlanTarget
  frozen: Record<string, TFreeze>
  onStart: (included: TResource[]) => void
  onClose: () => void
}) => {
  const [confirmedScope, setConfirmedScope] = useState(stage === 1)
  const headingRef = useRef<HTMLElement>(null)
  const bodyRef = useRef<HTMLDivElement>(null)
  const skipped = stageScope(stage).filter(({ id }) => frozen[id])
  const included = stageScope(stage).filter(({ id }) => !frozen[id])
  const lastStage = Math.max(...stageScope(stage).map(({ id }) => stageOf[id]))
  const skippedBanner = skipped.length ? (
    <Banner theme="warn" className="!p-3">
      <Text variant="subtext">
        {skipped.map(({ id }) => id).join(', ')}{' '}
        {skipped.length === 1 ? 'is' : 'are'} frozen and won’t be reconciled.
        Dependents use {skipped.length === 1 ? 'its' : 'their'} current outputs.
        Unfreeze from the resource row to include{' '}
        {skipped.length === 1 ? 'it' : 'them'}.
      </Text>
    </Banner>
  ) : null
  const first = included.find((item) => reconcilePlans[item.id])
  const externalOutputs = outputDependencies.filter(
    ([parent, child]) =>
      included.some(({ id }) => id === child) &&
      !included.some(({ id }) => id === parent)
  )
  useEffect(() => {
    if (bodyRef.current) bodyRef.current.scrollTop = 0
    if (window.matchMedia('(width < 96rem)').matches) {
      headingRef.current?.scrollIntoView({ block: 'start' })
    }
  }, [confirmedScope])
  return (
    <Card
      className={`!p-4 !gap-4 min-w-0 ${confirmedScope ? 'h-200' : ''}`}
      role="region"
      aria-label="Reconciliation review"
    >
      <header
        ref={headingRef}
        className="flex items-center justify-between gap-3 scroll-mt-20"
      >
        <div className="flex flex-col gap-1">
          <Text variant="h3" weight="strong">
            {!confirmedScope
              ? `Reconcile from stage ${stage}?`
              : stage === 1
                ? 'Plans · all stages'
                : `Plans · stages ${stage}–${lastStage}`}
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
        {confirmedScope ? (
          <div className="flex flex-col gap-3">
            <Text variant="subtext" theme="neutral">
              Review the first plan to start. Plans use currently published
              outputs and are refreshed before deployment if those outputs
              change.
            </Text>
            {skippedBanner}
            {included.some((item) => item.lifecycle?.pre.length) ? (
              <Banner theme="warn" className="!p-3">
                <Text variant="subtext">
                  Deployment can run configured lifecycle actions. Previewing
                  plans does not run these actions in this story.
                </Text>
              </Banner>
            ) : null}
            {included.map((item, index) => {
              const parents = driftingOutputParents(item.id, resources)
              const ready = Boolean(reconcilePlans[item.id])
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
                  label: ready
                    ? 'Use prepared deployment plan'
                    : 'Generate deployment plan',
                  icon: 'FileTextIcon',
                },
                {
                  label: 'Review and approve plan',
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
                  interactiveHeading
                  headerToggle
                  toggleLabel={`Toggle ${item.id} steps`}
                  className="border rounded-md bg-elevation-1"
                  headerClassName="!p-3"
                  heading={
                    <span className="flex flex-1 items-center gap-3 text-left min-w-0">
                      <Badge>{index + 1}</Badge>
                      <span className="flex flex-col gap-1 min-w-0">
                        <Text weight="strong" family="mono">
                          {item.id}
                        </Text>
                        <Text variant="subtext" theme="neutral">
                          {!reconcilePlans[item.id]
                            ? 'No changes'
                            : ready
                              ? 'Plan ready'
                              : 'Preparing plan…'}
                          {parents.length ? ' · May change' : ''}
                          {hooks ? ` · ${hooks} lifecycle actions` : ''}
                        </Text>
                      </span>
                    </span>
                  }
                >
                  {parents.length ? (
                    <Banner theme="warn" className="mx-4 mb-3">
                      <Text variant="subtext">
                        {mayChangeReason(item.id, frozen)}
                      </Text>
                    </Banner>
                  ) : null}
                  {ready ? (
                    <div className="flex flex-col gap-2 mx-4 mb-3">
                      <ChangePreview
                        resource={item}
                        category="plan"
                        target={target}
                      />
                    </div>
                  ) : null}
                  {reconcilePlans[item.id] ? (
                    <ol
                      aria-label={`Steps for ${item.id}`}
                      className="flex flex-col gap-3 mx-4 mb-3 pl-4 border-l"
                    >
                      {steps.map((entry, stepIndex) => (
                        <li key={stepIndex} className="flex items-start gap-3">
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
                  ) : null}
                </Expand>
              )
            })}
          </div>
        ) : (
          <>
            <Text>
              Reconcile stages {stage}–{lastStage}:{' '}
              {included.map(({ id }) => id).join(', ')}. Earlier stages stay
              unchanged.
            </Text>
            {skippedBanner}
            {externalOutputs.length ? (
              <Text variant="subtext">
                Plans use currently published outputs from{' '}
                {[...new Set(externalOutputs.map(([parent]) => parent))].join(
                  ', '
                )}
                . They won’t include outputs from future parent reconciliations.
              </Text>
            ) : null}
            <Banner theme="warn">
              <Text variant="subtext">
                Reconciling only part of the install can leave resources at
                different versions and make changes across your fleet harder to
                track.
              </Text>
            </Banner>
          </>
        )}
      </div>
      <footer className="border-t pt-4 flex flex-wrap items-center justify-between gap-3 -mx-4 px-4">
        <Text variant="subtext" theme="neutral">
          Simulation only
        </Text>
        <div className="flex flex-wrap items-center gap-3">
          <Button
            variant="primary"
            disabled={confirmedScope && !first}
            onClick={() =>
              confirmedScope ? onStart(included) : setConfirmedScope(true)
            }
          >
            {!confirmedScope
              ? 'Review plans'
              : first
                ? `Approve ${first.id} and start`
                : 'No plan to approve'}
          </Button>
        </div>
      </footer>
    </Card>
  )
}

type TReconcileKind = 'manual' | 'continuous'

const EnterModeModal = ({
  deployments,
  showChoice,
  onConfirm,
  ...props
}: {
  deployments: typeof existingDeployments
  showChoice: boolean
  onConfirm: (kind: TReconcileKind) => void
}) => {
  const [kind, setKind] = useState<TReconcileKind>('manual')
  const kindLabel = kind === 'manual' ? 'Manual' : 'Continuous'
  return (
    <Modal
      {...props}
      heading="Enter Reconcile mode?"
      primaryActionTrigger={{
        children: deployments.length
          ? showChoice
            ? `Cancel ${deployments.length} runs and start ${kindLabel}`
            : `Cancel ${deployments.length} runs and enter mode`
          : showChoice
            ? `Start ${kindLabel}`
            : 'Enter Reconcile mode',
        variant: deployments.length ? 'danger' : 'primary',
        onClick: () => onConfirm(kind),
      }}
    >
      {showChoice ? (
        <fieldset className="flex flex-col gap-1">
          <legend>
            <Text weight="strong">Choose how to reconcile</Text>
          </legend>
          {(
            [
              [
                'manual',
                'Manual',
                'Plans are prepared whenever the desired state changes. You choose a stage, review the plans and approve them.',
              ],
              [
                'continuous',
                'Continuous',
                'Reconciles automatically when app branch runs, install inputs, upstream outputs or state drift change. Plans are approved automatically when policies pass. A policy failure fails the run, as it does today. Frozen resources are skipped, and resources that keep drifting are paused and flagged.',
              ],
            ] as const
          ).map(([value, label, description]) => (
            <RadioInput
              key={value}
              name="reconcile-kind"
              value={value}
              checked={kind === value}
              onChange={() => setKind(value)}
              labelProps={{
                className: '!items-start',
                labelText: (
                  <span className="flex flex-col gap-1">
                    <Text weight="strong">{label}</Text>
                    <Text variant="subtext" theme="neutral">
                      {description}
                    </Text>
                  </span>
                ),
              }}
            />
          ))}
        </fieldset>
      ) : null}
      <Text>
        Deployments and runbooks with deploy steps are paused while Reconcile
        mode is on. Runbooks made only of actions, stack workflows, and action
        workflows keep running.
      </Text>
      {deployments.length ? (
        <>
          <Text>These runs must stop before plans can be prepared:</Text>
          <ul aria-label="Runs to cancel" className="flex flex-col gap-3">
            {deployments.map((run) => (
              <li
                key={run.resource}
                className="flex items-center justify-between gap-3"
              >
                <Text>{run.operation}</Text>
                <Status status={run.status} />
              </li>
            ))}
          </ul>
          <Text variant="subtext" theme="neutral">
            Canceling does not undo changes already applied.
          </Text>
        </>
      ) : null}
      <Text>These keep running because they only run actions:</Text>
      <ul aria-label="Runs that keep running" className="flex flex-col gap-3">
        {actionOnlyRunbooks.map((run) => (
          <li key={run.id} className="flex items-center justify-between gap-3">
            <Text>{run.operation}</Text>
            <Status status={run.status} />
          </li>
        ))}
      </ul>
    </Modal>
  )
}

const ReconcilePrototype = ({
  cancellationBlocked = false,
  hasExistingDeployments = true,
  freezable = false,
  continuous = false,
  onTargetRunChange,
}: {
  cancellationBlocked?: boolean
  hasExistingDeployments?: boolean
  freezable?: boolean
  continuous?: boolean
  onTargetRunChange?: (run: TPlanTarget['run']) => void
}) => {
  const [frozen, setFrozen] = useState<Record<string, TFreeze>>(
    freezable ? exampleFreeze : {}
  )
  const [reconcileKind, setReconcileKind] = useState<TReconcileKind>('manual')
  const [autoRun, setAutoRun] = useState(0)
  const drifting: Record<string, string> = continuous ? keepsDrifting : {}
  const denials = continuous ? policyDenials : {}
  const autoMode = continuous && reconcileKind === 'continuous'
  const freezeNote = useRef<HTMLTextAreaElement>(null)
  const freezeDate = useRef<HTMLInputElement>(null)
  const [search, setSearch] = useState('')
  const [kind, setKind] = useState<string>()
  const [driftType, setDriftType] = useState<TDriftType>()
  const [selectedLabels, setSelectedLabels] = useState<Set<string>>(new Set())
  const [operation, setOperation] = useState<TReconciliation>()
  const [reviewStage, setReviewStage] = useState<number>()
  const [hoverStage, setHoverStage] = useState<number>()
  const [mode, setMode] = useState<
    'off' | 'stopping' | 'blocked' | 'preparing' | 'on'
  >('off')
  const [showIntro, setShowIntro] = useState(true)
  const [target, setTarget] = useState(initialTarget)
  const [preparingFor, setPreparingFor] = useState<'template' | 'inputs'>()
  const modeEnabled = mode === 'on' || mode === 'preparing'
  const highlightStage = reviewStage ?? hoverStage
  const [deployments, setDeployments] = useState(
    hasExistingDeployments ? existingDeployments : []
  )
  const { addPanel, clearPanels, addModal, removeModal } = useSurfaces()
  const busy =
    !!operation &&
    !['cancelled', 'complete', 'failed'].includes(operation.phase)
  const busyRef = useRef(false)
  const current = operation?.included[operation.index]
  useEffect(() => {
    if (mode !== 'stopping' && mode !== 'preparing') return
    const timer = window.setTimeout(() => {
      if (mode === 'preparing') {
        setMode('on')
        setPreparingFor(undefined)
        if (autoMode) setAutoRun((count) => count + 1)
      } else if (cancellationBlocked) {
        setDeployments((runs) =>
          runs.filter(({ resource }) => resource === 'api')
        )
        setMode('blocked')
      } else {
        setDeployments([])
        setMode('preparing')
      }
    }, 1400)
    return () => window.clearTimeout(timer)
  }, [mode, cancellationBlocked, autoMode])
  useEffect(() => {
    if (!autoRun || busyRef.current) return
    const included = resources.filter(({ id }) => !frozen[id] && !drifting[id])
    const index = included.findIndex((item) => reconcilePlans[item.id])
    if (index < 0) return
    busyRef.current = true
    clearPanels()
    setReviewStage(undefined)
    setOperation({
      included,
      autoApprove: true,
      target,
      index,
      phase: 'applying',
    })
    // Only a new trigger starts a run; later state changes must not restart it.
  }, [autoRun])
  useEffect(() => {
    if (
      !operation ||
      !['planning', 'applying', 'stopping_reconcile'].includes(operation.phase)
    )
      return
    const timer = window.setTimeout(() => {
      if (operation.phase === 'stopping_reconcile') {
        busyRef.current = false
        setOperation({ ...operation, phase: 'cancelled' })
      } else if (operation.phase === 'applying' && denials[current.id]) {
        busyRef.current = false
        setOperation({ ...operation, phase: 'failed' })
      } else if (operation.phase === 'planning' && reconcilePlans[current.id]) {
        setOperation({
          ...operation,
          phase: operation.autoApprove ? 'applying' : 'review',
        })
      } else {
        const index = operation.included.findIndex(
          (item, index) => index > operation.index && reconcilePlans[item.id]
        )
        const complete = index === -1
        if (complete) busyRef.current = false
        const needsPlan =
          !complete &&
          driftingOutputParents(
            operation.included[index].id,
            operation.included
          ).length > 0
        setOperation({
          ...operation,
          index: complete ? operation.included.length : index,
          phase: complete
            ? 'complete'
            : needsPlan
              ? 'planning'
              : operation.autoApprove
                ? 'applying'
                : 'review',
        })
      }
    }, 3000)
    return () => window.clearTimeout(timer)
  }, [operation, current])
  const freeze = (resource: TResource) => {
    const consumers = outputDependencies
      .filter(([parent]) => parent === resource.id)
      .map(([, child]) => child)
    const modalId = addModal(
      <Modal
        heading={`Freeze deploys to ${resource.id}?`}
        primaryActionTrigger={{
          children: 'Freeze deploys',
          variant: 'primary',
          onClick: () => {
            setFrozen((current) => ({
              ...current,
              [resource.id]: {
                note: freezeNote.current?.value.trim() || 'No reason given.',
                until: freezeDate.current?.value || undefined,
              },
            }))
            removeModal(modalId)
          },
        }}
      >
        <Text>
          Reconciliation skips {resource.id} on this install until you unfreeze
          it, including reconciliation started by a new app branch run.
        </Text>
        {consumers.length ? (
          <Text variant="subtext" theme="neutral">
            {consumers.join(', ')} keep reconciling against {resource.id}’s
            current outputs, and their plans are marked “May change”.
          </Text>
        ) : null}
        <Textarea
          ref={freezeNote}
          labelProps={{ labelText: 'Reason' }}
          placeholder="Waiting for the customer maintenance window"
          minRows={2}
        />
        <Input
          ref={freezeDate}
          type="date"
          labelProps={{ labelText: 'Until (optional)' }}
          helperText="Only a reminder. Unfreezing is always manual."
        />
      </Modal>
    )
  }
  const unfreeze = (resource: TResource) => {
    const current = frozen[resource.id]
    const modalId = addModal(
      <Modal
        heading={`Unfreeze ${resource.id}?`}
        primaryActionTrigger={{
          children: 'Unfreeze',
          variant: 'primary',
          onClick: () => {
            removeModal(modalId)
            setFrozen(({ [resource.id]: _, ...rest }) => rest)
            if (autoMode && modeEnabled) setAutoRun((count) => count + 1)
          },
        }}
      >
        <Text>
          {autoMode && modeEnabled
            ? `Continuous reconcile starts right away and deploys ${resource.id} with its pending changes. Dependents that use its outputs are reconciled after it.`
            : `Reconciliation can deploy ${resource.id} again. It is included the next time you reconcile its stage.`}
        </Text>
        <LabeledValue label="Frozen because">
          <Text>
            {current.note}
            {current.until ? ` Frozen${freezeUntil(current)}.` : ''}
          </Text>
        </LabeledValue>
      </Modal>
    )
  }
  const exitMode = () => {
    const modalId = addModal(
      <Modal
        heading="Exit Reconcile mode?"
        primaryActionTrigger={{
          children: 'Exit Reconcile mode',
          variant: 'primary',
          onClick: () => {
            removeModal(modalId)
            clearPanels()
            setReviewStage(undefined)
            setMode('off')
          },
        }}
      >
        <Text>
          Deployments and runbooks with deploy steps can run again. Prepared
          plans are discarded
          {autoMode
            ? ', and continuous reconcile stops: new app branch runs, input updates and state drift no longer start reconciliation.'
            : '.'}
        </Text>
        <Text variant="subtext" theme="neutral">
          Resources keep their current state. Drift stays visible on this page,
          and you can enter Reconcile mode again at any time.
        </Text>
      </Modal>
    )
  }
  const start = (included: TResource[]) => {
    const index = included.findIndex((item) => reconcilePlans[item.id])
    if (mode !== 'on' || busyRef.current || index < 0) return
    busyRef.current = true
    clearPanels()
    setReviewStage(undefined)
    setOperation({
      included,
      autoApprove: false,
      target,
      index,
      phase: 'applying',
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
  const rowColumns = freezable
    ? 'grid-cols-[minmax(0,1.4fr)_minmax(0,1.6fr)_minmax(0,1.4fr)_15rem]'
    : 'grid-cols-[minmax(0,1.4fr)_minmax(0,1.6fr)_minmax(0,1.4fr)_8rem]'
  const inspect = (resource: TResource) => {
    addPanel(<ResourcePanel resource={resource} />)
  }
  const reconcile = (stage: number) => {
    if (mode !== 'on' || busyRef.current) return
    clearPanels()
    setReviewStage(stage)
  }
  const simulateUpdate = (source: 'template' | 'inputs') => {
    if (mode !== 'on') return
    clearPanels()
    setReviewStage(undefined)
    setPreparingFor(source)
    if (source === 'template') {
      setTarget({ ...target, run: 'next' })
      onTargetRunChange?.('next')
    } else {
      setTarget({ ...target, inputRevision: pinnedInputs + 1 })
    }
    setMode('preparing')
  }
  const enterMode = () => {
    const modalId = addModal(
      <EnterModeModal
        deployments={deployments}
        showChoice={continuous}
        onConfirm={(kind) => {
          removeModal(modalId)
          setReconcileKind(kind)
          setMode(deployments.length ? 'stopping' : 'preparing')
        }}
      />
    )
  }
  const planStatus = (resource: TResource) => {
    if ((mode !== 'on' && mode !== 'preparing') || !reconcilePlans[resource.id])
      return
    if (frozen[resource.id]) return 'Held · deploy freeze'
    if (drifting[resource.id]) return 'Paused · keeps drifting'
    const included = reviewStage
      ? stageScope(reviewStage)
      : (operation?.included ?? resources)
    if (!included.some(({ id }) => id === resource.id)) return
    const index =
      operation?.included.findIndex(({ id }) => id === resource.id) ?? -1
    if (!reviewStage && operation && index >= 0 && index < operation.index)
      return 'Applied'
    const remaining =
      !reviewStage && operation
        ? operation.included.slice(operation.index)
        : included
    if (
      mode === 'preparing' ||
      (current?.id === resource.id && operation?.phase === 'planning')
    )
      return 'Preparing plan…'
    if (
      driftingOutputParents(resource.id, reviewStage ? resources : remaining)
        .length
    )
      return 'Plan may change'
    if (current?.id === resource.id && operation?.phase === 'applying')
      return 'Applying…'
    return 'Plan ready'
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
  return (
    <PageSection className="h-full overflow-auto">
      <SectionHeader
        title="Reconcile"
        description="Review deployment plans and reconcile the install in dependency order."
        status={
          <Badge theme={modeEnabled ? 'info' : 'neutral'}>
            Reconcile mode{' '}
            {!modeEnabled
              ? 'off'
              : !continuous
                ? 'on'
                : autoMode
                  ? '· Continuous'
                  : '· Manual'}
          </Badge>
        }
        actions={
          modeEnabled ? (
            <div className="flex flex-wrap gap-2">
              {continuous ? (
                <Button
                  disabled={mode === 'preparing'}
                  onClick={() => {
                    if (autoMode) {
                      setReconcileKind('manual')
                      setOperation((active) =>
                        active ? { ...active, autoApprove: false } : active
                      )
                    } else {
                      setReconcileKind('continuous')
                      setAutoRun((count) => count + 1)
                    }
                  }}
                >
                  Switch to {autoMode ? 'Manual' : 'Continuous'}
                </Button>
              ) : null}
              <Button
                disabled={busy || mode === 'preparing'}
                onClick={exitMode}
              >
                Exit Reconcile mode
              </Button>
            </div>
          ) : (
            <Button
              variant="primary"
              disabled={mode !== 'off'}
              onClick={enterMode}
            >
              Enter Reconcile mode
            </Button>
          )
        }
      />
      {showIntro ? (
        <Banner
          theme="info"
          onDismiss={() => setShowIntro(false)}
          className="dark:!text-blue-300"
        >
          <div className="flex flex-col gap-1">
            <Text weight="strong">How reconciliation works</Text>
            <Text variant="subtext">
              Enter Reconcile mode to prepare plans. Reconcile all from stage 1,
              or start at a later stage to include it and every stage after it.
              State drift is as of the latest scan.
            </Text>
          </div>
        </Banner>
      ) : null}
      {mode !== 'off' ? (
        <Banner theme={mode === 'blocked' ? 'warn' : 'info'}>
          <div role="status" className="flex flex-wrap items-center gap-3">
            {mode === 'stopping' || mode === 'preparing' ? <Loading /> : null}
            <Text variant="subtext">
              {mode === 'stopping'
                ? 'Waiting for deployments and deploy runbooks to stop…'
                : mode === 'blocked'
                  ? 'Deploy api has not stopped. Reconcile mode is still off.'
                  : mode === 'preparing'
                    ? `${
                        preparingFor === 'template'
                          ? 'New app branch run. Preparing plans for template changes, starting at sandbox…'
                          : preparingFor === 'inputs'
                            ? 'Install inputs updated. Preparing plans for input changes, starting at sandbox…'
                            : 'Preparing plans from currently published outputs.'
                      }${autoMode ? ' Reconciliation starts automatically.' : preparingFor ? '' : ' No reconciliation has started.'}`
                    : autoMode
                      ? 'Continuous reconcile is on. App branch runs, install input updates, upstream outputs and state drift start reconciliation automatically. Plans are approved automatically when policies pass.'
                      : 'Plans are ready. Choose a stage to review them. Deployments and runbooks with deploy steps are paused until you exit Reconcile mode. Action-only runbooks still run.'}
            </Text>
            {mode === 'blocked' ? (
              <Button onClick={() => setMode('off')}>Back</Button>
            ) : null}
          </div>
        </Banner>
      ) : null}
      <div className="flex flex-wrap gap-6">
        <LabeledValue
          label={
            modeEnabled
              ? 'Pinned app branch run · main'
              : 'Desired app branch run · main'
          }
        >
          <RunRef origin={{ run: runs[target.run] }} href="#run" />
        </LabeledValue>
        <LabeledValue
          label={modeEnabled ? 'Pinned install inputs' : 'Install inputs'}
        >
          <Text>Revision {target.inputRevision}</Text>
        </LabeledValue>
        {modeEnabled ? (
          <div className="flex flex-wrap items-center gap-2">
            <Text variant="label" theme="neutral">
              Simulate an update
            </Text>
            <Button
              size="sm"
              disabled={mode !== 'on' || busy || target.run === 'next'}
              onClick={() => simulateUpdate('template')}
            >
              New app branch run
            </Button>
            <Button
              size="sm"
              disabled={
                mode !== 'on' || busy || target.inputRevision > pinnedInputs
              }
              onClick={() => simulateUpdate('inputs')}
            >
              Update install inputs
            </Button>
          </div>
        ) : null}
      </div>
      {operation ? (
        <Card aria-label="Reconciliation progress">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <Text weight="strong">
              {operation.phase === 'complete'
                ? 'Reconciliation completed · demo'
                : operation.phase === 'cancelled'
                  ? 'Reconciliation stopped · demo'
                  : operation.phase === 'failed'
                    ? 'Reconciliation failed · demo'
                    : operation.phase === 'stopping_reconcile'
                      ? 'Stopping reconciliation'
                      : 'Reconciliation in progress'}
            </Text>
            {['planning', 'review', 'applying'].includes(operation.phase) ? (
              <div className="flex flex-wrap items-center gap-3">
                {operation.autoApprove ? (
                  <Badge theme="info">
                    {autoMode
                      ? 'Auto-approved when policies pass'
                      : 'All plans pre-approved'}
                  </Badge>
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
          <Text variant="subtext" theme="neutral">
            Run target: {runs[operation.target.run].sha} · Input revision{' '}
            {operation.target.inputRevision}
            {(() => {
              const skipped = resources.filter(
                ({ id }) =>
                  !operation.included.some((item) => item.id === id) &&
                  (frozen[id] || drifting[id])
              )
              return skipped.length
                ? ` · Skipped: ${skipped
                    .map(({ id }) =>
                      frozen[id] ? `${id} (frozen)` : `${id} (keeps drifting)`
                    )
                    .join(', ')}`
                : ''
            })()}
          </Text>
          {operation.phase === 'failed' ? (
            <>
              <Banner theme="error">
                <Text variant="subtext">
                  {current.id}: Policy check failed. {denials[current.id]}
                </Text>
              </Banner>
              <Text variant="subtext" theme="neutral">
                The deployment failed like any other policy failure. Resources
                after {current.id} were not reconciled. Applied:{' '}
                {operation.included
                  .slice(0, operation.index)
                  .filter((item) => reconcilePlans[item.id])
                  .map(({ id }) => id)
                  .join(', ') || 'none'}
                .
              </Text>
            </>
          ) : ['complete', 'cancelled'].includes(operation.phase) ? (
            <>
              <Text>
                No reconciliation work remains active.{' '}
                {modeEnabled
                  ? 'Reconcile mode stays on until you exit it.'
                  : 'Deployments and deploy runbooks are available again.'}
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
                Ready plans are reused. Plans affected by new upstream outputs
                are refreshed before deployment.
                {operation.autoApprove
                  ? autoMode
                    ? ' Plans apply without individual review when policies pass.'
                    : ' All plans in this scope are authorized to apply without individual review.'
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
                                : operation.phase === 'failed'
                                  ? 'error'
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
                              ? (planStatus(item) ?? 'No changes')
                              : operation.phase === 'planning'
                                ? 'Generating plan…'
                                : operation.phase === 'failed'
                                  ? 'Policy check failed'
                                  : operation.phase === 'review'
                                    ? 'Awaiting approval'
                                    : denials[item.id]
                                      ? 'Checking policies…'
                                      : 'Applying…'}
                        </Status>
                      </div>
                    </li>
                  ))}
                </ol>
                {operation.phase === 'planning' ? (
                  <Text variant="subtext" className="lg:col-span-2">
                    Refreshing the plan for {current.id} with updated upstream
                    outputs. No changes are applying yet.
                  </Text>
                ) : operation.phase === 'review' ? (
                  <section
                    aria-label={`Plan for ${current.id}`}
                    className="flex flex-col gap-4 min-w-0 lg:col-span-2"
                  >
                    <Text weight="strong">Review plan · {current.id}</Text>
                    {driftingOutputParents(current.id, operation.included)
                      .length ? (
                      <Badge theme="info">
                        Refreshed with upstream outputs
                      </Badge>
                    ) : null}
                    <ChangePreview
                      resource={current}
                      category="plan"
                      target={operation.target}
                      refreshedOutputs={driftingOutputParents(
                        current.id,
                        operation.included
                      )}
                    />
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
                    Applying {current.id}. Dependent plans may change after this
                    deployment publishes its outputs.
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
        <Text variant="subtext" theme="neutral">
          {visible.length} of {resources.length} resources · Filters only change
          visibility
        </Text>
      </div>
      <div
        className={`grid gap-4 min-w-0 ${reviewStage ? '2xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]' : ''}`}
      >
        <div className="min-w-0 flex flex-col gap-3">
          <div
            aria-label="Resources by stage"
            className="overflow-x-auto rounded-lg border"
          >
            <div className="min-w-[760px]">
              <div
                aria-hidden="true"
                className={`grid ${rowColumns} gap-4 px-4 py-2 bg-cool-grey-100 dark:bg-dark-grey-700`}
              >
                {['Resource', 'Drift', modeEnabled ? 'Plan' : '', ''].map(
                  (label, i) => (
                    <Text key={i} variant="label" theme="neutral">
                      {label}
                    </Text>
                  )
                )}
              </div>
              {visible.length === 0 ? (
                <div className="py-8">
                  <EmptyState
                    variant="table"
                    emptyTitle="No matching resources"
                    emptyMessage="Clear the search or type filter to see resources."
                  />
                </div>
              ) : null}
              {[...new Set(visible.map(({ id }) => stageOf[id]))]
                .sort()
                .map((stage) => {
                  const members = visible.filter(
                    ({ id }) => stageOf[id] === stage
                  )
                  const scope = stageScope(stage)
                  const lastStage = Math.max(
                    ...scope.map(({ id }) => stageOf[id])
                  )
                  const inScope =
                    highlightStage !== undefined && stage >= highlightStage
                  const dimmed = highlightStage !== undefined && !inScope
                  const hasWork = scope.some((resource) => !isSynced(resource))
                  return (
                    <section
                      key={stage}
                      aria-label={`Stage ${stage}`}
                      data-in-scope={inScope ? '' : undefined}
                      className={`border-t transition-opacity ${dimmed ? 'opacity-55' : ''} ${inScope ? 'bg-primary-50/60 dark:bg-primary-900/20 shadow-[inset_2px_0_0_var(--color-primary-500)]' : ''}`}
                    >
                      <div className="flex items-center gap-3 px-4 pt-3 pb-1">
                        <span className="flex size-6 items-center justify-center rounded-full border text-xs font-strong">
                          {stage}
                        </span>
                        <Text weight="strong">Stage {stage}</Text>
                        <Text variant="subtext" theme="neutral">
                          {members.length} resource
                          {members.length === 1 ? '' : 's'}
                        </Text>
                        {mode === 'on' && hasWork ? (
                          <span
                            onMouseEnter={() => setHoverStage(stage)}
                            onMouseLeave={() => setHoverStage(undefined)}
                            onFocus={() => setHoverStage(stage)}
                            onBlur={() => setHoverStage(undefined)}
                          >
                            <Button
                              size="sm"
                              variant={stage === 1 ? 'primary' : 'secondary'}
                              aria-label={
                                stage === 1
                                  ? 'Reconcile all'
                                  : `Reconcile stage ${stage}`
                              }
                              disabled={busy}
                              onClick={() => reconcile(stage)}
                              tooltipProps={{
                                position: 'bottom',
                                tipContent: busy
                                  ? 'Reconciliation has exclusive deployment access.'
                                  : `${
                                      stage === lastStage
                                        ? `Reconciles stage ${stage} · ${scope.length} resource${scope.length === 1 ? '' : 's'}`
                                        : `Reconciles stages ${stage}–${lastStage} · ${scope.length} resources`
                                    }${scope
                                      .filter(({ id }) => frozen[id])
                                      .map(({ id }) => ` · ${id} is frozen`)
                                      .join('')}`,
                              }}
                            >
                              <Icon variant="ArrowsClockwiseIcon" />
                              {stage === 1 ? 'Reconcile all' : 'Reconcile'}
                            </Button>
                          </span>
                        ) : null}
                      </div>
                      <div className="ml-7 border-l pl-6 pb-2">
                        {members.map((resource, index) => {
                          const status = planStatus(resource)
                          return (
                            <div
                              key={resource.id}
                              data-resource={resource.id}
                              className={`grid ${rowColumns} items-center gap-4 py-2 pr-4 -ml-6 pl-6 ${index ? 'border-t' : ''}`}
                            >
                              <div className="flex items-center gap-2">
                                <Button
                                  variant="ghost"
                                  size="sm"
                                  onClick={() => inspect(resource)}
                                >
                                  <Text family="mono" weight="strong">
                                    {resource.id}
                                  </Text>
                                </Button>
                                {frozen[resource.id] ? (
                                  <Tooltip
                                    position="bottom"
                                    tipContentClassName="!whitespace-normal !w-72"
                                    tipContent={`Frozen by Jane Doe${freezeUntil(frozen[resource.id])}. ${frozen[resource.id].note}`}
                                  >
                                    <span tabIndex={0} className="cursor-help">
                                      <Badge size="xs" theme="warn">
                                        <Icon variant="LockIcon" size="10" />{' '}
                                        Frozen
                                      </Badge>
                                    </span>
                                  </Tooltip>
                                ) : null}
                                {drifting[resource.id] ? (
                                  <Tooltip
                                    position="bottom"
                                    tipContentClassName="!whitespace-normal !w-72"
                                    tipContent={`${drifting[resource.id]} Continuous reconcile skips ${resource.id} until the cause is fixed. You can still reconcile its stage manually.`}
                                  >
                                    <span tabIndex={0} className="cursor-help">
                                      <Badge size="xs" theme="error">
                                        Keeps drifting
                                      </Badge>
                                    </span>
                                  </Tooltip>
                                ) : null}
                              </div>
                              <div className="flex flex-wrap items-center gap-1.5">
                                {isSynced(resource) ? (
                                  <Status status="success">In sync</Status>
                                ) : (
                                  <>
                                    <DriftTiles resource={resource} />
                                    {!resource.drift && !resource.verified ? (
                                      <Text variant="label" theme="neutral">
                                        No recent state scan
                                      </Text>
                                    ) : null}
                                  </>
                                )}
                              </div>
                              <div>
                                {!modeEnabled ? null : status ===
                                  'Plan may change' ? (
                                  <Tooltip
                                    position="bottom"
                                    tipContentClassName="!whitespace-normal !w-72"
                                    tipContent={mayChangeReason(
                                      resource.id,
                                      frozen
                                    )}
                                  >
                                    <span
                                      tabIndex={0}
                                      className="cursor-help underline decoration-dotted underline-offset-4"
                                    >
                                      <Status status="warn">{status}</Status>
                                    </span>
                                  </Tooltip>
                                ) : status ? (
                                  <Status
                                    status={
                                      status === 'Applied'
                                        ? 'success'
                                        : status === 'Held · deploy freeze' ||
                                            status === 'Paused · keeps drifting'
                                          ? 'warn'
                                          : 'running'
                                    }
                                  >
                                    {status}
                                  </Status>
                                ) : (
                                  <Text variant="subtext" theme="neutral">
                                    —
                                  </Text>
                                )}
                              </div>
                              <div className="flex justify-end gap-1">
                                {driftTypesOf(resource).length === 0 ? null : (
                                  <Button
                                    size="sm"
                                    variant="ghost"
                                    aria-label={`View changes for ${resource.id}`}
                                    onClick={() => inspect(resource)}
                                  >
                                    <Icon variant="EyeIcon" />
                                    View changes
                                  </Button>
                                )}
                                {freezable ? (
                                  <Button
                                    size="sm"
                                    variant="ghost"
                                    disabled={busy}
                                    aria-label={`${frozen[resource.id] ? 'Unfreeze' : 'Freeze'} ${resource.id}`}
                                    tooltipProps={
                                      busy
                                        ? {
                                            tipContent:
                                              'Available after this reconciliation finishes.',
                                          }
                                        : undefined
                                    }
                                    onClick={() =>
                                      frozen[resource.id]
                                        ? unfreeze(resource)
                                        : freeze(resource)
                                    }
                                  >
                                    <Icon
                                      variant={
                                        frozen[resource.id]
                                          ? 'LockOpenIcon'
                                          : 'LockIcon'
                                      }
                                    />
                                    {frozen[resource.id]
                                      ? 'Unfreeze'
                                      : 'Freeze'}
                                  </Button>
                                ) : null}
                              </div>
                            </div>
                          )
                        })}
                      </div>
                    </section>
                  )
                })}
              <div className="flex flex-wrap justify-between gap-2 border-t px-4 py-3">
                <Text variant="subtext" theme="neutral">
                  Reconciling a stage includes every later stage.
                </Text>
                <Text variant="subtext" theme="neutral">
                  State checked 09:15 UTC
                </Text>
              </div>
            </div>
          </div>
        </div>
        {reviewStage ? (
          <div className="min-w-0 order-first 2xl:order-last scroll-mt-20">
            <ReconcileReview
              key={reviewStage}
              stage={reviewStage}
              target={target}
              frozen={frozen}
              onStart={start}
              onClose={() => setReviewStage(undefined)}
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

export const Stages = () => <ReconcilePrototype />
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
const InstallShell = ({
  freezable = false,
  continuous = false,
}: {
  freezable?: boolean
  continuous?: boolean
}) => {
  const navigate = useNavigate()
  const [run, setRun] = useState<TPlanTarget['run']>('desired')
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
                  <RunRef origin={{ run: runs[run] }} href="#run" />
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
                    <ReconcilePrototype
                      freezable={freezable}
                      continuous={continuous}
                      onTargetRunChange={setRun}
                    />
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
export const InstallPage = () => <InstallShell />
InstallPage.storyName = 'Install page'
export const InstallPageDeployFreeze = () => <InstallShell freezable />
InstallPageDeployFreeze.storyName = 'Install page with deploy freeze'
export const InstallPageContinuousReconcile = () => (
  <InstallShell freezable continuous />
)
InstallPageContinuousReconcile.storyName =
  'Install page with deploy freeze and continuous reconcile'
