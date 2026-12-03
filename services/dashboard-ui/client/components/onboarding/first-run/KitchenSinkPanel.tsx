import { useEffect, useState, type ReactNode } from 'react'
import { Button } from '@/components/common/Button'
import { Code } from '@/components/common/Code'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { cn } from '@/utils/classnames'
import {
  KITCHEN_SINK_LABEL,
  KITCHEN_SINK_REPO,
  KITCHEN_SINK_URL,
  KITCHEN_SINK_VARIANTS,
  TRACKED_GIT_BRANCH,
  buildStages,
  testAccountLabel,
  type TCloud,
  type TPath,
  type TStageId,
} from './constants'
import { RepoChip } from './shared'

const BODY_ID = 'kitchen-sink-panel'

export const KitchenSinkPanel = ({
  path,
  cloud,
  defaultOpen = false,
}: {
  path: TPath
  cloud: TCloud
  defaultOpen?: boolean
}) => {
  const [open, setOpen] = useState(defaultOpen)
  useEffect(() => setOpen(defaultOpen), [defaultOpen])

  if (path !== 'example' || cloud === 'azure') return null

  const source: Partial<Record<TStageId, ReactNode>> = {
    sandbox: <RepoChip repo={KITCHEN_SINK_VARIANTS[cloud].sandbox} />,
    components: (
      <>
        <RepoChip repo={KITCHEN_SINK_REPO} />
        <Code variant="inline">{TRACKED_GIT_BRANCH}</Code>
      </>
    ),
  }

  return (
    <section className="flex flex-col rounded-md border border-dashed dark:bg-elevation-1" aria-label={`${KITCHEN_SINK_LABEL} app`}>
      <div className="flex flex-wrap items-center gap-2 p-1.5">
        <button
          type="button"
          aria-expanded={open}
          aria-controls={BODY_ID}
          onClick={() => setOpen((prev) => !prev)}
          className="flex min-w-64 flex-1 cursor-pointer items-center justify-between gap-3 rounded-md px-2.5 py-2 text-left transition-colors hover:bg-black/5 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary-400/80 dark:hover:bg-white/5"
        >
          <span className="flex min-w-0 items-center gap-3">
            <Icon variant="TireIcon" size={20} theme="neutral" className="shrink-0" />
            <span className="flex min-w-0 flex-col">
              <Text variant="body" weight="strong">
                What&apos;s in the {KITCHEN_SINK_LABEL} app
              </Text>
              <Text variant="subtext" theme="neutral">
                The runner, sandbox and components Nuon creates in {testAccountLabel(cloud)}.
              </Text>
            </span>
          </span>
          <Text
            as="span"
            variant="subtext"
            weight="strong"
            flex
            nowrap
            className="shrink-0 text-primary-600 dark:text-primary-400"
          >
            {open ? 'Hide details' : 'Show details'}
            <span
              className={cn(
                'flex transition-transform duration-fast ease-cubic motion-reduce:transition-none',
                open && 'rotate-180'
              )}
              aria-hidden
            >
              <Icon variant="CaretDownIcon" size={14} weight="bold" />
            </span>
          </Text>
        </button>
        <Button
          variant="secondary"
          size="sm"
          href={KITCHEN_SINK_URL}
          target="_blank"
          rel="noreferrer"
          className="mx-2.5 my-1"
        >
          <Icon variant="GitHub" size={14} /> View on GitHub
        </Button>
      </div>
      <div
        id={BODY_ID}
        className={cn(
          'grid transition-[grid-template-rows,opacity,visibility] duration-fast ease-cubic motion-reduce:transition-none',
          open ? 'visible grid-rows-[1fr] opacity-100' : 'invisible grid-rows-[0fr] opacity-0'
        )}
      >
        <div className="overflow-hidden">
          <ol className="grid gap-4 border-t border-dashed p-4 md:grid-cols-3">
            {buildStages(cloud, KITCHEN_SINK_LABEL).map((stage, index) => (
              <li key={stage.id} className="flex flex-col gap-1.5">
                <div className="flex items-center gap-2">
                  <span className="flex size-5 shrink-0 items-center justify-center rounded-full ring-1 ring-neutral-200 dark:ring-neutral-700">
                    <Text variant="label" weight="strong" theme="neutral">
                      {index + 1}
                    </Text>
                  </span>
                  <Text variant="body" weight="strong">
                    {stage.label}
                  </Text>
                </div>
                <Text variant="subtext" theme="neutral">
                  {stage.blurb}
                </Text>
                {source[stage.id] ? (
                  <div className="flex flex-wrap items-center gap-1.5">{source[stage.id]}</div>
                ) : null}
              </li>
            ))}
          </ol>
        </div>
      </div>
    </section>
  )
}
