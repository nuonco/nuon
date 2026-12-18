import type { ReactNode } from 'react'
import {
  ContextTooltip,
  type TContextTooltipItem,
} from '@/components/common/ContextTooltip'
import { Icon } from '@/components/common/Icon'
import { LabelBadge } from '@/components/common/LabelBadge'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import type { TAppFleetInstall } from '@/types'
import { humanize } from '@/utils/string-utils'
import { NO_SIGNAL, ROLLOUT_OPTIONS } from './fleet-utils'

const rolloutLabel = (rollout?: string) =>
  ROLLOUT_OPTIONS.find((option) => option.value === rollout)?.label ??
  (rollout ? humanize(rollout) : 'Unknown')

export const fleetInstallContextItems = (
  install: TAppFleetInstall,
  labelColors?: Record<string, string>
): TContextTooltipItem[] => {
  const health = install.health
  const healthMissing = !health || health === NO_SIGNAL
  const runner = install.runner_status || 'unknown'
  const labelEntries = Object.entries(install.labels ?? {}).sort(([a], [b]) =>
    a.localeCompare(b)
  )

  return [
    {
      id: 'id',
      title: 'ID',
      subtitle: (
        <Text variant="label" family="mono">
          {install.id}
        </Text>
      ),
      leftContent: <Icon variant="InfoIcon" size={16} />,
    },
    {
      id: 'group',
      title: 'Install group',
      subtitle: install.app_branch_group || 'None',
      leftContent: <Icon variant="UsersThreeIcon" size={16} />,
    },
    {
      id: 'rollout',
      title: 'Desired config',
      subtitle: rolloutLabel(install.rollout),
      leftContent: <Icon variant="GitBranchIcon" size={16} />,
    },
    {
      id: 'health',
      title: 'Health',
      subtitle: healthMissing ? 'No health signal' : humanize(health),
      leftContent: healthMissing ? (
        <Icon variant="MinusIcon" size={16} />
      ) : (
        <Status status={health} isWithoutText variant="timeline" iconSize={16} />
      ),
    },
    {
      id: 'runner',
      title: 'Runner',
      subtitle: humanize(runner),
      leftContent: (
        <Status status={runner} isWithoutText variant="timeline" iconSize={16} />
      ),
    },
    ...(labelEntries.length
      ? [
          {
            id: 'labels',
            title: 'Labels',
            subtitle: (
              <span className="flex flex-wrap gap-1">
                {labelEntries.map(([key, value]) => (
                  <LabelBadge
                    key={key}
                    size="sm"
                    labelKey={key}
                    labelValue={value}
                    customColor={labelColors?.[key]}
                  />
                ))}
              </span>
            ),
            leftContent: <Icon variant="TagIcon" size={16} />,
          } satisfies TContextTooltipItem,
        ]
      : []),
  ]
}

export const FleetInstallContextTooltip = ({
  install,
  labelColors,
  children,
  position = 'top',
}: {
  install: TAppFleetInstall
  labelColors?: Record<string, string>
  children: ReactNode
  position?: 'top' | 'bottom' | 'left' | 'right'
}) => (
  <ContextTooltip
    position={position}
    width="w-72"
    wrapItems
    maxHeight="max-h-80"
    title={install.name ?? install.id}
    items={fleetInstallContextItems(install, labelColors)}
  >
    {children}
  </ContextTooltip>
)
