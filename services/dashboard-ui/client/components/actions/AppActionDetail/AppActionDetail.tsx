import type { ReactNode } from 'react'
import { Badge } from '@/components/common/Badge'
import { Code } from '@/components/common/Code'
import { Duration } from '@/components/common/Duration'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Text } from '@/components/common/Text'
import { ActionStep } from '@/components/actions/ActionStep'
import { ActionTriggerType } from '@/components/actions/ActionTriggerType'
import { DetailHeader } from '@/components/layout/DetailHeader'
import { DetailPage } from '@/components/layout/DetailPage'
import { SectionHeader } from '@/components/layout/SectionHeader'
import type {
  TActionConfig,
  TActionConfigStep,
  TActionConfigTriggerType,
} from '@/types'
import { sortByIdx } from '@/utils/action-utils'

export interface IAppActionDetail {
  isLoading?: boolean
  title?: string
  actionId?: string
  identity?: ReactNode
  config?: TActionConfig | null
  componentPath?: (componentId?: string) => string
  steps?: TActionConfigStep[]
}

export const AppActionDetail = ({
  isLoading = false,
  title,
  actionId,
  identity,
  config,
  componentPath,
  steps,
}: IAppActionDetail) => {
  const sortedSteps = steps ? sortByIdx(steps) : undefined

  return (
    <DetailPage
      header={
        <DetailHeader
          title={title}
          loading={isLoading}
          loadingWidth={20}
          id={actionId}
          identity={identity}
          metadata={
            isLoading ? (
              <>
                <LabeledValue label="Timeout" loading />
                <LabeledValue label="Kube config" loading />
                <LabeledValue label="Triggers" loading />
              </>
            ) : config ? (
              <>
                {config?.timeout ? (
                  <LabeledValue label="Timeout">
                    <Duration
                      nanoseconds={config?.timeout}
                      variant="subtext"
                    />
                  </LabeledValue>
                ) : null}

                <LabeledValue label="Kube config">
                  <Badge
                    theme={config?.enable_kube_config ? 'info' : 'warn'}
                    variant="code"
                    size="sm"
                  >
                    {config?.enable_kube_config ? 'Enabled' : 'Disabled'}
                  </Badge>
                </LabeledValue>

                {config?.image ? (
                  <LabeledValue label="Container image">
                    <Code variant="inline">{config.image}</Code>
                  </LabeledValue>
                ) : null}

                {config.triggers?.length ? (
                  <LabeledValue label="Triggers">
                    <div className="flex flex-col gap-2">
                      {config.triggers.map((trigger) => (
                        <div
                          key={trigger.id}
                          className="flex items-center gap-2 flex-wrap"
                        >
                          <ActionTriggerType
                            size="sm"
                            triggerType={
                              trigger.type as TActionConfigTriggerType
                            }
                            componentName={trigger?.component?.name}
                            componentPath={componentPath?.(
                              trigger?.component_id
                            )}
                            cronSchedule={trigger?.cron_schedule}
                          />
                        </div>
                      ))}
                    </div>
                  </LabeledValue>
                ) : null}

                {config.break_glass_role_arn ? (
                  <LabeledValue label="Break glass role">
                    <Code variant="inline">{config.break_glass_role_arn}</Code>
                    <Text variant="subtext" theme="neutral">
                      Must be enabled in the install stack before running this
                      action.
                    </Text>
                  </LabeledValue>
                ) : null}

                {config.role ? (
                  <LabeledValue label="Execution role">
                    <Code variant="inline">{config.role}</Code>
                  </LabeledValue>
                ) : null}
              </>
            ) : null
          }
        />
      }
    >
      <div className="flex flex-col gap-4">
        <SectionHeader title="Steps" />
        {sortedSteps?.length ? (
          <div className="grid grid-cols-1 gap-4">
            {sortedSteps.map((step, i) => (
              <ActionStep key={step.id} step={step} index={i} />
            ))}
          </div>
        ) : (
          <Text theme="neutral">No steps configured.</Text>
        )}
      </div>
    </DetailPage>
  )
}
