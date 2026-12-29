import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Menu } from '@/components/common/Menu'
import { SplitButton } from '@/components/common/SplitButton'

export interface IInstallRunbookRowActions {
  hasReadme: boolean
  onRun: () => void
  onViewConfig: () => void
  onViewHistory: () => void
  onViewReadme: () => void
  runbookId: string
}

export const InstallRunbookRowActions = ({
  hasReadme,
  onRun,
  onViewConfig,
  onViewHistory,
  onViewReadme,
  runbookId,
}: IInstallRunbookRowActions) => (
  <SplitButton
    size="sm"
    variant="secondary"
    buttonProps={{
      children: (
        <>
          Run runbook
          <Icon variant="PlayIcon" />
        </>
      ),
      onClick: onRun,
    }}
    dropdownProps={{
      alignment: 'right',
      id: `runbook-row-actions-${runbookId}`,
      children: (
        <Menu>
          <Button onClick={onViewConfig}>
            View config
            <Icon variant="SlidersHorizontalIcon" />
          </Button>
          {hasReadme ? (
            <Button onClick={onViewReadme}>
              View readme
              <Icon variant="BookOpenTextIcon" />
            </Button>
          ) : null}
          <Button onClick={onViewHistory}>
            View history
            <Icon variant="ClockCounterClockwiseIcon" />
          </Button>
        </Menu>
      ),
    }}
  />
)
