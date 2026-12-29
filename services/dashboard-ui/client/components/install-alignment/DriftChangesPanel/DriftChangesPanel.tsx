import { Text } from '@/components/common/Text'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import {
  DriftChangesDetails,
  type IDriftChangesDetails,
} from './DriftChangesDetails'

export type TDriftChangesSection = IDriftChangesDetails

export const DriftChangesPanel = ({
  resourceName,
  inputs,
  outputs,
  noChanges,
  ...props
}: IPanel & {
  resourceName?: string
  inputs: TDriftChangesSection
  outputs: TDriftChangesSection
  noChanges: boolean
}) => {
  return (
    <Panel
      {...props}
      heading={`${resourceName ?? 'Resource'} · Changes`}
      size="half"
      data-testid="drift-changes-panel"
    >
      <div
        className="flex flex-col gap-6 shrink-0"
        data-testid="drift-changes-details"
      >
        <Text variant="subtext" theme="neutral">
          Removed lines show previously applied or consumed values. Added lines
          show desired inputs or current upstream outputs. Sensitive input
          values are masked.
        </Text>
        <DriftChangesDetails {...inputs} />
        <DriftChangesDetails {...outputs} />
        {noChanges ? (
          <Text variant="subtext" theme="neutral">
            No input or output changes found.
          </Text>
        ) : null}
      </div>
    </Panel>
  )
}
