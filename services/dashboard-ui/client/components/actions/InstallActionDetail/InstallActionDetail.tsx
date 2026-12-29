import type { ReactNode } from 'react'
import { Badge } from '@/components/common/Badge'
import { Button } from '@/components/common/Button'
import { Code } from '@/components/common/Code'
import { Icon } from '@/components/common/Icon'
import { LabeledStatus } from '@/components/common/LabeledStatus'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Duration } from '@/components/common/Duration'
import { ActionStep } from '@/components/actions/ActionStep'
import { ActionTriggerType } from '@/components/actions/ActionTriggerType'
import { DetailHeader } from '@/components/layout/DetailHeader'
import { DetailPage } from '@/components/layout/DetailPage'
import { SectionHeader } from '@/components/layout/SectionHeader'
import type {
  TActionConfigStep,
  TActionConfigTrigger,
  TActionConfigTriggerType,
  TInstallAction,
} from '@/types'
import { sortByIdx } from '@/utils/action-utils'

export interface IInstallActionDetail {
  isLoading?: boolean
  title?: string
  actionWorkflowId?: string
  identity?: ReactNode
  historyButton?: ReactNode
  banners?: ReactNode
  removed?: boolean
  hasManualTrigger?: boolean
  manualRunButton?: ReactNode
  lastRun?: NonNullable<TInstallAction['runs']>[number] | null
  kubeConfigEnabled?: boolean | { bool?: boolean; valid?: boolean } | null
  timeout?: number
  actionImage?: string
  triggers?: TActionConfigTrigger[]
  triggerComponentPath?: (trigger: TActionConfigTrigger) => string | undefined
  lastTriggerType?: string
  lastTriggerComponentName?: string
  lastTriggerComponentPath?: string
  installActionBreakGlassRole?: string
  breakGlassRoleArn?: string
  executionRole?: string
  steps?: TActionConfigStep[]
}

export const InstallActionDetail = ({
  isLoading = false,
  title,
  actionWorkflowId,
  identity,
  historyButton,
  banners,
  removed = false,
  hasManualTrigger = false,
  manualRunButton,
  lastRun,
  kubeConfigEnabled,
  timeout,
  actionImage,
  triggers,
  triggerComponentPath,
  lastTriggerType,
  lastTriggerComponentName,
  lastTriggerComponentPath,
  installActionBreakGlassRole,
  breakGlassRoleArn,
  executionRole,
  steps = [],
}: IInstallActionDetail) => {
  return (
    <DetailPage
      header={
        <DetailHeader
          title={title}
          loading={isLoading}
          loadingWidth={20}
          id={actionWorkflowId}
          identity={identity}
          actions={
            <>
              {historyButton}
              {hasManualTrigger ? (
                removed ? (
                  <Button
                    variant="primary"
                    disabled
                    tooltipProps={{
                      position: 'left',
                      tipContent:
                        "This action is no longer in this install's current branch run.",
                    }}
                  >
                    Run action
                    <Icon variant="PlayIcon" />
                  </Button>
                ) : (
                  manualRunButton
                )
              ) : null}
            </>
          }
          metadata={
            isLoading ? (
              <>
                <LabeledStatus label="Last status" loading />
                <LabeledValue label="Kube config" loading />
                <LabeledValue label="Timeout" loading />
              </>
            ) : (
              <>
                {lastRun ? (
                  <LabeledStatus
                    label="Last status"
                    statusProps={{ status: lastRun.status_v2?.status }}
                    tooltipProps={{
                      position: 'top',
                      tipContent:
                        lastRun.status_v2?.status_human_description,
                    }}
                  />
                ) : null}
                <LabeledValue label="Kube config">
                  <Badge
                    theme={kubeConfigEnabled ? 'info' : 'warn'}
                    variant="code"
                    size="sm"
                  >
                    {kubeConfigEnabled ? 'Enabled' : 'Disabled'}
                  </Badge>
                </LabeledValue>
                <LabeledValue label="Timeout">
                  <Duration nanoseconds={timeout} variant="subtext" />
                </LabeledValue>
                {actionImage ? (
                  <LabeledValue label="Container image">
                    <Code variant="inline">{actionImage}</Code>
                  </LabeledValue>
                ) : null}
                {triggers?.length ? (
                  <LabeledValue label="Triggers">
                    <div className="flex flex-col gap-2">
                      {triggers.map((trigger) => (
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
                            componentPath={triggerComponentPath?.(trigger)}
                            cronSchedule={trigger?.cron_schedule}
                          />
                        </div>
                      ))}
                    </div>
                  </LabeledValue>
                ) : null}
                {lastRun ? (
                  <LabeledValue label="Last trigger">
                    <ActionTriggerType
                      size="sm"
                      triggerType={
                        lastTriggerType as TActionConfigTriggerType
                      }
                      componentName={lastTriggerComponentName}
                      componentPath={lastTriggerComponentPath}
                    />
                  </LabeledValue>
                ) : null}
              </>
            )
          }
        />
      }
      banners={banners}
    >
      {installActionBreakGlassRole ? (
        <div className="flex flex-col gap-4">
          <SectionHeader
            title="Break glass role"
            status={
              <Status
                status={breakGlassRoleArn ? 'provisioned' : 'not-provisioned'}
              >
                {breakGlassRoleArn ? 'Provisioned' : 'Not provisioned'}
              </Status>
            }
          />
          {breakGlassRoleArn ? (
            <div className="flex flex-col gap-2">
              <Text variant="body" weight="strong">
                Role assumed while running this action
              </Text>
              <Code variant="default">{breakGlassRoleArn}</Code>
            </div>
          ) : (
            <div className="flex flex-col gap-2">
              <Text variant="body">
                Break glass role must be enabled in the install stack before
                running this action.
              </Text>
              <Code variant="default">{installActionBreakGlassRole}</Code>
            </div>
          )}
        </div>
      ) : null}

      {executionRole ? (
        <div className="flex flex-col gap-2">
          <SectionHeader
            title="Execution role"
            description="IAM role used when executing this action."
          />
          <Code variant="inline">{executionRole}</Code>
        </div>
      ) : null}

      <div className="flex flex-col gap-4">
        <SectionHeader title="Steps" />
        {sortByIdx(steps).map((step, i) => (
          <ActionStep key={step.id ?? i} index={i} step={step} />
        ))}
      </div>
    </DetailPage>
  )
}
