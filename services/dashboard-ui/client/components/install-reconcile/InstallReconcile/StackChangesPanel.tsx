import { useQuery } from '@tanstack/react-query'
import { extractSections } from '@/components/approvals/plan-diffs/app-config/AppConfigDiff'
import { TemplateChangesContent } from '@/components/branches/ConfigChanges'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Text } from '@/components/common/Text'
import { RunRef, useOriginHref } from '@/components/install-alignment/LiveBuild'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import { useInstallPage } from '@/hooks/use-install-path'
import { getAppConfigDiff } from '@/lib'
import type {
  TInstallOverviewCommit,
  TInstallResourceSyncStatusResource,
} from '@/types'

const stackSections = new Set([
  'stack',
  'runner',
  'permissions',
  'break_glass',
  'secrets',
])

export const StackChangesPanel = ({
  stack,
  desiredRun,
  ...panel
}: IPanel & {
  stack: TInstallResourceSyncStatusResource
  desiredRun?: TInstallOverviewCommit
}) => {
  const { org, install } = useInstallPage()
  const originHref = useOriginHref()
  const orgId = org.id
  const appId = install.app_id
  const configId = stack.expected_config_id
  const oldConfigId = stack.applied_config_id
  const { data, isLoading, isError } = useQuery({
    queryKey: ['app-config-diff', orgId, appId, configId, oldConfigId],
    queryFn: () =>
      getAppConfigDiff({ orgId, appId, configId: configId!, oldConfigId }),
    enabled: !!configId && !!oldConfigId,
  })
  const sections = extractSections(data?.diff).filter(({ sectionKey }) =>
    stackSections.has(sectionKey)
  )
  return (
    <Panel {...panel} heading="Stack template changes" size="half">
      <div className="flex flex-col gap-4">
        {desiredRun ? (
          <LabeledValue label="Target branch run">
            <RunRef
              origin={{ run: desiredRun }}
              href={originHref({ run: desiredRun })}
            />
          </LabeledValue>
        ) : null}
        <Text variant="subtext" theme="neutral">
          {stack.stack?.applied_version_source === 'inferred'
            ? 'Inferred applied configuration'
            : 'Applied configuration'}{' '}
          → desired configuration. The customer applies the stack in their cloud
          account. Reconciliation can continue while they do.
        </Text>
        {data && !sections.length ? (
          <Text>
            No stack configuration differences found. Check stack history for
            the status of each version.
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
}
