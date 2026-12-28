import { useQuery } from '@tanstack/react-query'
import { extractSections } from '@/components/approvals/plan-diffs/app-config/AppConfigDiff'
import { useOriginHref } from '@/components/install-alignment/LiveBuild'
import type { IPanel } from '@/components/surfaces/Panel'
import { useInstallPage } from '@/hooks/use-install-path'
import { getAppConfigDiff } from '@/lib'
import type {
  TInstallOverviewCommit,
  TInstallResourceSyncStatusResource,
} from '@/types'
import { StackChangesPanel } from './StackChangesPanel'

const stackSections = new Set([
  'stack',
  'runner',
  'permissions',
  'break_glass',
  'secrets',
])

export interface IStackChangesPanelContainer extends IPanel {
  stack: TInstallResourceSyncStatusResource
  desiredRun?: TInstallOverviewCommit
}

export const StackChangesPanelContainer = ({
  stack,
  desiredRun,
  ...panel
}: IStackChangesPanelContainer) => {
  const { org, install } = useInstallPage()
  const originHref = useOriginHref()
  const orgId = org.id
  const appId = install.app_id
  const configId = stack.expected_config_id
  const oldConfigId = stack.applied_config_id
  const { data, isLoading, isError, isSuccess } = useQuery({
    queryKey: ['app-config-diff', orgId, appId, configId, oldConfigId],
    queryFn: () =>
      getAppConfigDiff({ orgId, appId, configId: configId!, oldConfigId }),
    enabled: !!configId && !!oldConfigId,
  })
  const sections = extractSections(data?.diff).filter(({ sectionKey }) =>
    stackSections.has(sectionKey)
  )

  return (
    <StackChangesPanel
      {...panel}
      stack={stack}
      desiredRun={desiredRun}
      desiredHref={desiredRun ? originHref({ run: desiredRun }) : undefined}
      sections={sections}
      isLoading={isLoading}
      isError={isError}
      isSuccess={isSuccess}
    />
  )
}
