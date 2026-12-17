import { AppConfigDiff } from '@/components/branches/AppConfigDiff'
import { Badge } from '@/components/common/Badge'
import { Divider } from '@/components/common/Divider'
import { Icon } from '@/components/common/Icon'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import type { TInstallAppConfigVersion } from '@/types'
import { useInstallLink } from '@/hooks/use-install-path'
import {
  installVersionSource,
  resolveInstallVersionStatus,
} from './install-version-utils'

export interface IInstallVersionDetails extends IPanel {
  version: TInstallAppConfigVersion
  orgId?: string
  installId?: string
  appId?: string
}

export const InstallVersionDetails = ({
  version,
  orgId,
  installId,
  appId,
  ...props
}: IInstallVersionDetails) => {
  const installLink = useInstallLink()
  const branchRun = version?.app_branch_run
  const isBranchRun = !!branchRun || !!version?.app_branch_run_id
  const commit = branchRun?.vcs_connection_commit
  const fullMessage = commit?.message?.trim()
  const subject = fullMessage?.split('\n')[0]?.trim()
  const hasCommitDetails =
    !!subject || !!commit?.sha || !!commit?.author_name || !!branchRun?.pr_number
  const metadata = Object.entries(version?.metadata ?? {})

  return (
    <Panel heading={isBranchRun ? 'Applied run' : 'Applied sync'} size="half" {...props}>
      <div className="flex items-center gap-2">
        <Status variant="badge" status={resolveInstallVersionStatus(version)} />
        <Badge size="sm" theme="neutral">
          {installVersionSource(version)}
        </Badge>
      </div>

      <div className="grid grid-cols-2 gap-4">
        <LabeledValue label="Applied">
          {version?.created_at ? (
            <Time
              variant="subtext"
              time={version.created_at}
              format="relative"
            />
          ) : (
            <Icon variant="MinusIcon" />
          )}
        </LabeledValue>
        {branchRun?.app_branch?.name ? (
          <LabeledValue label="App branch">
            <Badge size="sm" theme="info">
              {branchRun.app_branch.name}
            </Badge>
          </LabeledValue>
        ) : null}
      </div>

      {commit && hasCommitDetails ? (
        <LabeledValue label="Commit">
          <span className="flex flex-col gap-1">
            {fullMessage ? (
              <Text variant="subtext" className="whitespace-pre-line">
                {fullMessage}
              </Text>
            ) : null}
            <span className="flex flex-wrap items-center gap-2">
              {!subject && commit.sha ? (
                <Badge size="sm" variant="code">
                  {commit.sha.slice(0, 7)}
                </Badge>
              ) : null}
              {commit.author_name ? (
                <Text variant="subtext" theme="neutral">
                  {commit.author_name}
                </Text>
              ) : null}
              {branchRun?.pr_number ? (
                <Badge size="sm" theme="neutral">
                  PR #{branchRun.pr_number}
                </Badge>
              ) : null}
            </span>
          </span>
        </LabeledValue>
      ) : null}

      {metadata.length > 0 ? (
        <LabeledValue label="Metadata">
          <span className="flex flex-wrap items-center gap-2">
            {metadata.map(([key, value]) => (
              <Badge key={key} size="sm" theme="neutral">
                {key}: {value}
              </Badge>
            ))}
          </span>
        </LabeledValue>
      ) : null}

      <div className="flex flex-wrap items-center gap-4">
        {orgId && appId && branchRun?.workflow_id && branchRun?.app_branch?.id ? (
          <Link
            href={`/${orgId}/apps/${appId}/branches/${branchRun.app_branch.id}/runs/${branchRun.workflow_id}`}
          >
            View branch run
          </Link>
        ) : null}
        {orgId && installId && version?.workflow_id ? (
          <Link href={installLink({ orgId: orgId, installId: installId, suffix: `/workflows/${version.workflow_id}` })}>
            View workflow
          </Link>
        ) : null}
      </div>

      {version?.new_app_config_id && appId ? (
        <>
          <Divider dividerWord="Config diff" />
          <AppConfigDiff
            appConfigId={version.new_app_config_id}
            oldConfigId={version.old_app_config_id}
            appId={appId}
          />
        </>
      ) : null}
    </Panel>
  )
}
