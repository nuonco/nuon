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

const VIOLATION_KINDS = {
  deny: {
    theme: 'error',
    iconVariant: 'XCircleIcon',
    fallback: 'Policy check failed',
    heading: ['Policy violation', 'Policy violations'],
    label: ['violation', 'violations'],
  },
  warn: {
    theme: 'warn',
    iconVariant: 'WarningIcon',
    fallback: 'Policy warning',
    heading: ['Policy warning', 'Policy warnings'],
    label: ['warning', 'warnings'],
  },
} as const

export interface IPolicyViolationsTooltip {
  kind: keyof typeof VIOLATION_KINDS
  violations: PolicyViolation[]
}

export const PolicyViolationsTooltip = ({
  kind,
  violations,
}: IPolicyViolationsTooltip) => {
  const config = VIOLATION_KINDS[kind]
  const plural = violations.length === 1 ? 0 : 1

  return (
    <ContextTooltip
      title={config.heading[plural]}
      showCount
      wrapItems
      width="w-96"
      maxHeight="max-h-72"
      position="top"
      items={violations.map((violation, index) => ({
        id: `${violation.policy_id}-${index}`,
        leftContent: (
          <Icon variant={config.iconVariant} theme={config.theme} size={16} />
        ),
        title: violation.message || config.fallback,
      }))}
    >
      <Text
        variant="subtext"
        weight="strong"
        theme={config.theme}
        className="cursor-help"
        nowrap
      >
        {violations.length} {config.label[plural]}
      </Text>
    </ContextTooltip>
  )
}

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
        <PolicyViolationsTooltip kind="deny" violations={denyViolations} />
      ) : null}
      {warnCount > 0 ? (
        <PolicyViolationsTooltip kind="warn" violations={warnViolations} />
      ) : null}
    </div>
  )
}
