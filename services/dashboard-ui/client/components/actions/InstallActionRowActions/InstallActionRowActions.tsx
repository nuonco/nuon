import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Menu } from '@/components/common/Menu'
import { SplitButton } from '@/components/common/SplitButton'

export interface IInstallActionRowActions {
  actionId: string
  canStart: boolean
  disabledReason?: string
  onRun: () => void
  onViewConfig: () => void
  onViewHistory: () => void
}

export const InstallActionRowActions = ({
  actionId,
  canStart,
  disabledReason,
  onRun,
  onViewConfig,
  onViewHistory,
}: IInstallActionRowActions) => (
  <SplitButton
    size="sm"
    variant="secondary"
    buttonProps={{
      children: (
        <>
          Run action
          <Icon variant="PlayIcon" />
        </>
      ),
      disabled: !canStart,
      onClick: onRun,
      tooltipProps: disabledReason
        ? { position: 'left', tipContent: disabledReason }
        : undefined,
    }}
    dropdownProps={{
      alignment: 'right',
      id: `action-row-actions-${actionId}`,
      children: (
        <Menu>
          <Button onClick={onViewConfig}>
            View config
            <Icon variant="SlidersHorizontalIcon" />
          </Button>
          <Button onClick={onViewHistory}>
            View history
            <Icon variant="ClockCounterClockwiseIcon" />
          </Button>
        </Menu>
      ),
    }}
  />
)
