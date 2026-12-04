import { useRef, useState, type KeyboardEvent } from 'react'
import { Banner } from '@/components/common/Banner'
import { Card } from '@/components/common/Card'
import { Icon } from '@/components/common/Icon'
import { Link } from '@/components/common/Link'
import { Text } from '@/components/common/Text'
import { useAuth } from '@/hooks/use-auth'
import { useFirstRun } from '@/hooks/use-first-run'
import { trackEvent } from '@/lib/posthog-analytics'
import type { IWizardStepComponentProps } from '@/providers/onboarding-wizard-provider'
import type { TAPIError } from '@/types'
import { cn } from '@/utils/classnames'
import {
  CLOUD_CONNECT,
  CLOUD_ICON,
  DOCS_CLI,
  DOCS_MCP,
  KITCHEN_SINK_LABEL,
  SANDBOX_PARTS,
  buildStages,
  defaultRegion,
  isCloud,
  watchCommand,
  watchPrompt,
  type IBuildStage,
  type TCloud,
  type TPath,
  type TStageId,
} from './constants'
import { KitchenSinkPanel } from './KitchenSinkPanel'
import { clearFirstRunSession } from './session'
import { CopyBlock, FirstRunCloudRegion, NextButton } from './shared'

const ProvisionAccountView = ({
  stages,
  cloud,
  region,
}: {
  stages: IBuildStage[]
  cloud: TCloud
  region: string
}) => {
  const [picked, setPicked] = useState<TStageId>('runner')
  const buttons = useRef<(HTMLButtonElement | null)[]>([])
  const onStageKeyDown = (event: KeyboardEvent<HTMLButtonElement>, index: number) => {
    const last = stages.length - 1
    const next =
      event.key === 'ArrowDown'
        ? Math.min(index + 1, last)
        : event.key === 'ArrowUp'
          ? Math.max(index - 1, 0)
          : event.key === 'Home'
            ? 0
            : event.key === 'End'
              ? last
              : null
    if (next === null) return
    event.preventDefault()
    setPicked(stages[next].id)
    buttons.current[next]?.focus()
  }
  const regionClass = (id: TStageId) =>
    picked === id
      ? 'ring-2 ring-primary-500 bg-primary-50 dark:bg-primary-950/40'
      : 'ring-1 ring-neutral-200 dark:ring-neutral-700 bg-background'

  return (
    <div className="flex flex-col gap-5 md:flex-row">
      <ol className="flex shrink-0 flex-col gap-2 md:w-60" aria-label="What the install builds">
        {stages.map((stage, index) => {
          const on = picked === stage.id
          return (
            <li key={stage.id}>
              <button
                ref={(el) => {
                  buttons.current[index] = el
                }}
                type="button"
                aria-pressed={on}
                onClick={() => setPicked(stage.id)}
                onKeyDown={(event) => onStageKeyDown(event, index)}
                className={cn(
                  'flex w-full cursor-pointer flex-col gap-1.5 rounded-lg px-3 py-2.5 text-left transition-colors',
                  'focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary-500',
                  on
                    ? 'ring-1 ring-primary-500 bg-primary-50 dark:bg-primary-950/40'
                    : 'ring-1 ring-neutral-200 dark:ring-neutral-700 hover:bg-neutral-50 dark:hover:bg-neutral-900'
                )}
              >
                <span className="flex items-center gap-2.5">
                  <span
                    className={cn(
                      'flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-[11px] font-semibold ring-2',
                      on
                        ? 'bg-primary-50 text-primary-800 ring-primary-500 dark:bg-primary-950 dark:text-primary-200'
                        : 'bg-background text-neutral-500 ring-neutral-200 dark:ring-neutral-700'
                    )}
                  >
                    {index + 1}
                  </span>
                  <Text variant="body" weight="strong" className="min-w-0 flex-1">
                    {stage.label}
                  </Text>
                </span>
                {on ? (
                  <Text variant="subtext" theme="neutral" className="pl-8">
                    {stage.blurb}
                  </Text>
                ) : null}
              </button>
            </li>
          )
        })}
      </ol>

      <div className="flex min-w-0 flex-1 flex-col gap-3 rounded-xl p-4 ring-1 ring-neutral-200 dark:ring-neutral-700">
        <div className="flex items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <Icon variant={CLOUD_ICON[cloud]} size={18} />
            <Text variant="base" weight="strong">
              Your test {CLOUD_CONNECT[cloud].accountNoun}
            </Text>
          </div>
          <FirstRunCloudRegion cloud={cloud} region={region} variant="subtext" theme="neutral" />
        </div>

        <div className={cn('flex flex-col rounded-lg px-3.5 py-3 transition-colors', regionClass('runner'))}>
          <Text variant="body" weight="strong">
            Nuon runner
          </Text>
          <Text variant="subtext" theme="neutral">
            Starts on the machine your stack created and builds everything below from inside your account.
          </Text>
        </div>

        <div className={cn('flex flex-col gap-3 rounded-lg p-3.5 transition-colors', regionClass('sandbox'))}>
          <Text variant="body" weight="strong">
            Nuon sandbox
          </Text>
          <div className="flex flex-wrap gap-2">
            {SANDBOX_PARTS.map((part) => (
              <span
                key={part}
                className="rounded-md bg-background px-2 py-1 font-mono text-xs ring-1 ring-neutral-300 dark:ring-neutral-600"
              >
                {part}
              </span>
            ))}
          </div>
          <div
            className={cn('flex flex-col rounded-lg px-3.5 py-3 transition-colors', regionClass('components'))}
          >
            <Text variant="body" weight="strong">
              Your components
            </Text>
            <Text variant="subtext" theme="neutral">
              Terraform, Helm charts and images land here once the sandbox is up.
            </Text>
          </div>
        </div>
      </div>
    </div>
  )
}

export interface IProvisionStepView {
  path: TPath
  cloud: TCloud
  appName: string
  region: string
  installId: string
  finishing?: boolean
  error?: string
  onFinish: () => void
  onBack?: () => void
}

export const ProvisionStepView = ({
  path,
  cloud,
  appName,
  region,
  installId,
  finishing,
  error,
  onFinish,
  onBack,
}: IProvisionStepView) => {
  const command = watchCommand(installId)
  const [showBuild, setShowBuild] = useState(false)
  return (
    <div className="flex flex-col gap-6">
      <div className="grid gap-4 sm:grid-cols-2">
        <Card className="!gap-3 !p-4 dark:bg-elevation-1">
          <div className="flex flex-col gap-1">
            <Text variant="body" weight="strong" flex className="items-center gap-2">
              <Icon variant="TerminalWindowIcon" size={16} /> Watch it from the CLI
            </Text>
            <Text variant="subtext" theme="neutral">
              Streams each step of the install to your terminal.
            </Text>
          </div>
          <CopyBlock text={command} label="Copy command" mono />
          <Text variant="subtext" theme="neutral" flex className="mt-auto flex-wrap items-center gap-x-1.5 gap-y-1">
            Needs the Nuon CLI:
            <Link href={DOCS_CLI} isExternal textVariant="subtext">
              Install it
            </Link>
          </Text>
        </Card>
        <Card className="!gap-3 !p-4 dark:bg-elevation-1">
          <div className="flex flex-col gap-1">
            <Text variant="body" weight="strong" flex className="items-center gap-2">
              <Icon variant="RobotIcon" size={16} /> Watch it from your agent
            </Text>
            <Text variant="subtext" theme="neutral">
              Your agent follows the install step by step and explains any failure from its logs.
            </Text>
          </div>
          <CopyBlock text={watchPrompt(appName)} label="Copy prompt" />
          <Text variant="subtext" theme="neutral" flex className="mt-auto flex-wrap items-center gap-x-1.5 gap-y-1">
            Needs the Nuon MCP server:
            <Link href={DOCS_MCP} isExternal textVariant="subtext">
              Set it up
            </Link>
          </Text>
        </Card>
      </div>
      {path === 'own' ? (
        <Card className="!gap-0 !p-0 dark:bg-elevation-1">
          <button
            type="button"
            aria-expanded={showBuild}
            aria-controls="provision-build-order"
            onClick={() => setShowBuild((open) => !open)}
            className="flex w-full cursor-pointer items-center justify-between gap-3 rounded-md px-5 py-4 text-left hover:bg-neutral-50 focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary-600 dark:hover:bg-neutral-900"
          >
            <span className="flex flex-col">
              <Text variant="body" weight="strong">
                What Nuon builds in your test {CLOUD_CONNECT[cloud].accountNoun}
              </Text>
              <Text variant="subtext" theme="neutral">
                The runner, then the sandbox, then your components.
              </Text>
            </span>
            <span className={cn('flex transition-transform duration-300', showBuild && 'rotate-180')} aria-hidden>
              <Icon variant="CaretDownIcon" size={14} weight="bold" theme="neutral" />
            </span>
          </button>
          {showBuild ? (
            <div id="provision-build-order" className="border-t p-5">
              <ProvisionAccountView stages={buildStages(cloud, appName)} cloud={cloud} region={region} />
            </div>
          ) : null}
        </Card>
      ) : null}
      <KitchenSinkPanel path={path} cloud={cloud} />
      {error ? <Banner theme="error">{error}</Banner> : null}
      <NextButton label="Go to deploy workflow" onClick={onFinish} onBack={onBack} loading={finishing} />
    </div>
  )
}

const readString = (value: unknown) => (typeof value === 'string' ? value : '')

export const ProvisionStep = ({ sharedData, onGoBack }: IWizardStepComponentProps) => {
  const { orgId, journey } = useFirstRun()
  const { user } = useAuth()
  const cloud: TCloud = isCloud(sharedData.cloud) ? sharedData.cloud : 'aws'
  const installId = readString(sharedData.install_id)
  const workflowId = readString(sharedData.workflow_id)
  const path: TPath = sharedData.path === 'own' ? 'own' : 'example'
  const appName = path === 'own' ? readString(sharedData.app_name) : KITCHEN_SINK_LABEL
  const region = readString(sharedData.region) || defaultRegion(cloud)
  const [finishing, setFinishing] = useState(false)
  const [error, setError] = useState<string>()

  const finish = async () => {
    setFinishing(true)
    setError(undefined)
    try {
      await journey.complete()
      clearFirstRunSession(user?.sub)
      trackEvent({
        event: 'onboarding_complete',
        status: 'ok',
        user,
        props: { installId, path: sharedData.path, cloud },
      })
      window.location.assign(
        workflowId
          ? `/${orgId}/installs/${installId}/history/${workflowId}`
          : `/${orgId}/installs/${installId}/history`
      )
    } catch (err) {
      trackEvent({
        event: 'onboarding_complete',
        status: 'error',
        user,
        props: { installId, err: (err as TAPIError)?.error },
      })
      setError((err as TAPIError)?.description || 'Unable to finish onboarding.')
      setFinishing(false)
    }
  }

  return (
    <ProvisionStepView
      path={path}
      cloud={cloud}
      appName={appName}
      region={region}
      installId={installId}
      finishing={finishing}
      error={error}
      onFinish={finish}
      onBack={onGoBack}
    />
  )
}
