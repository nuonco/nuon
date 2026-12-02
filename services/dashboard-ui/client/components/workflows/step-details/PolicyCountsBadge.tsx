'use client'

import { ContextTooltip } from '@/components/common/ContextTooltip'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import type { TWorkflowStep } from '@/types'
import {
  getPolicyViolationCounts,
  type PolicyViolation,
} from '@/utils/workflow-utils'

interface IPolicyCountsBadge {
  step: TWorkflowStep
}

const ViolationsTooltip = ({
  heading,
  theme,
  iconVariant,
  violations,
  fallback,
  label,
}: {
  heading: string
  theme: 'error' | 'warn'
  iconVariant: 'XCircleIcon' | 'WarningIcon'
  violations: PolicyViolation[]
  fallback: string
  label: string
}) => (
  <ContextTooltip
    title={heading}
    showCount
    wrapItems
    width="w-96"
    maxHeight="max-h-72"
    position="top"
    items={violations.map((violation, index) => ({
      id: `${violation.policy_id}-${index}`,
      leftContent: <Icon variant={iconVariant} theme={theme} size={16} />,
      title: violation.message || fallback,
    }))}
  >
    <Text
      variant="subtext"
      weight="strong"
      theme={theme}
      className="cursor-help"
    >
      {label}
    </Text>
  </ContextTooltip>
)

export const PolicyCountsBadge = ({ step }: IPolicyCountsBadge) => {
  const {
    denyCount,
    warnCount,
    denyViolations,
    warnViolations,
    hasPolicyData,
  } = getPolicyViolationCounts(step)

  if (!hasPolicyData) {
    return null
  }

  return (
    <div className="flex items-center gap-3">
      {denyCount > 0 ? (
        <ViolationsTooltip
          heading={denyCount === 1 ? 'Policy violation' : 'Policy violations'}
          theme="error"
          iconVariant="XCircleIcon"
          violations={denyViolations}
          fallback="Policy check failed"
          label={`${denyCount} ${denyCount === 1 ? 'violation' : 'violations'}`}
        />
      ) : null}
      {warnCount > 0 ? (
        <ViolationsTooltip
          heading={warnCount === 1 ? 'Policy warning' : 'Policy warnings'}
          theme="warn"
          iconVariant="WarningIcon"
          violations={warnViolations}
          fallback="Policy warning"
          label={`${warnCount} ${warnCount === 1 ? 'warning' : 'warnings'}`}
        />
      ) : null}
    </div>
  )
}
