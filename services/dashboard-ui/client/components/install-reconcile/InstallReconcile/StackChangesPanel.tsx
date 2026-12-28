import type { DiffSectionData } from '@/components/approvals/plan-diffs/app-config/AppConfigDiff'
import { TemplateChangesContent } from '@/components/branches/ConfigChanges'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Text } from '@/components/common/Text'
import { RunRef } from '@/components/install-alignment/LiveBuild'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import type {
  TInstallOverviewCommit,
  TInstallResourceSyncStatusResource,
} from '@/types'

export interface IStackChangesPanel extends IPanel {
  desiredHref?: string
  desiredRun?: TInstallOverviewCommit
  isError?: boolean
  isLoading?: boolean
  isSuccess?: boolean
  sections: DiffSectionData[]
  stack: TInstallResourceSyncStatusResource
}

export const StackChangesPanel = ({
  desiredHref,
  desiredRun,
  isError,
  isLoading,
  isSuccess,
  sections,
  stack,
  ...panel
}: IStackChangesPanel) => (
  <Panel {...panel} heading="Stack template changes" size="half">
    <div className="flex flex-col gap-4">
      {desiredRun ? (
        <LabeledValue label="Target branch run">
          <RunRef origin={{ run: desiredRun }} href={desiredHref} />
        </LabeledValue>
      ) : null}
      <Text variant="subtext" theme="neutral">
        {stack.stack?.applied_version_source === 'inferred'
          ? 'Inferred applied run'
          : 'Applied run'}{' '}
        → target run. The customer applies the stack in their cloud account.
        Reconciliation can continue while they do.
      </Text>
      {isSuccess && !sections.length ? (
        <Text>
          No stack configuration differences found. Check stack history for the
          status of each version.
        </Text>
      ) : (
        <TemplateChangesContent
          sections={sections}
          isLoading={isLoading}
          isError={isError}
        />
      )}
    </div>
  </Panel>
)
