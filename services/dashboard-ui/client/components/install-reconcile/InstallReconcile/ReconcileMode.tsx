import { Badge } from '@/components/common/Badge'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Loading } from '@/components/common/Loading'
import { Text } from '@/components/common/Text'
import { Tooltip } from '@/components/common/Tooltip'
import { SectionHeader } from '@/components/layout/SectionHeader'
import type { TInstallReconcileMode } from '@/types'

import type { IInstallReconcile } from './InstallReconcile'

export const ReconcileMode = ({
  data,
  isUpdatingMode,
  onSwitchMode,
  onExitMode,
  onForceCancelDrain,
}: Pick<
  IInstallReconcile,
  | 'data'
  | 'isUpdatingMode'
  | 'onSwitchMode'
  | 'onExitMode'
  | 'onForceCancelDrain'
>) => {
  const mode: TInstallReconcileMode =
    data?.mode === 'manual' || data?.mode === 'continuous' ? data.mode : 'off'
  const modeEnabled = mode === 'manual' || mode === 'continuous'
  const continuous = mode === 'continuous'
  const draining = !!data?.draining
  const run = data?.latest_run
  const runActive = !!run?.active
  const modeLabel = !modeEnabled ? 'Off' : continuous ? 'Continuous' : 'Manual'

  const modeActions =
    modeEnabled && (onSwitchMode || onExitMode) ? (
      <div className="flex flex-wrap items-center gap-2">
        {onSwitchMode ? (
          <Button
            variant="secondary"
            disabled={draining || isUpdatingMode}
            tooltipProps={
              draining
                ? {
                    className: 'inline-flex',
                    tipContent:
                      'Cannot switch mode — waiting for active deployments to stop',
                  }
                : undefined
            }
            onClick={() => onSwitchMode(continuous ? 'manual' : 'continuous')}
          >
            Switch to {continuous ? 'manual' : 'continuous'}
          </Button>
        ) : null}
        {onExitMode ? (
          <Button
            variant="secondary"
            disabled={runActive || isUpdatingMode}
            tooltipProps={
              runActive
                ? {
                    className: 'inline-flex',
                    tipContent:
                      'Cannot exit — cancel the active reconcile first',
                  }
                : undefined
            }
            onClick={onExitMode}
          >
            Exit reconcile mode
          </Button>
        ) : null}
      </div>
    ) : undefined

  return (
    <>
      <SectionHeader
        title="Reconcile mode"
        description="Review deployment scope and reconcile the install in dependency order."
        status={
          <Tooltip
            tipContent={
              continuous
                ? 'Changes reconcile automatically. Plans approve automatically when policies pass.'
                : 'Start each cycle manually. Deployments and runbooks with deploy steps pause in reconcile mode.'
            }
          >
            <Badge theme={modeEnabled ? 'info' : 'neutral'}>{modeLabel}</Badge>
          </Tooltip>
        }
        actions={modeActions}
      />

      {modeEnabled && draining ? (
        <Banner theme="warn">
          <div
            role="status"
            className="flex flex-wrap items-center justify-between gap-3 w-full"
          >
            <div className="flex items-center gap-3">
              <Loading />
              <Text variant="subtext">
                Waiting for active deployments and deploy runbooks to finish
                their current step group before stopping.
              </Text>
            </div>
            {onForceCancelDrain ? (
              <Button
                size="sm"
                variant="danger"
                disabled={isUpdatingMode}
                onClick={onForceCancelDrain}
              >
                Force cancel runs
              </Button>
            ) : null}
          </div>
        </Banner>
      ) : null}

      {run?.restart_stage ? (
        <Banner theme="info">
          <div role="status" className="flex flex-wrap items-center gap-3">
            <Loading />
            <Text variant="subtext">
              Restart requested. The current run stops after its active step
              group, then a new run starts from stage {run.restart_stage}.
            </Text>
          </div>
        </Banner>
      ) : null}
    </>
  )
}
