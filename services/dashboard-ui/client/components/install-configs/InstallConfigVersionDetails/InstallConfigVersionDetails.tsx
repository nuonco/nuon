import { Badge } from '@/components/common/Badge'
import { Divider } from '@/components/common/Divider'
import { ID } from '@/components/common/ID'
import { Icon } from '@/components/common/Icon'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Loading } from '@/components/common/Loading'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { DiffSection } from '@/components/diffs/DiffSection'
import { DiffSections } from '@/components/diffs/DiffSections'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import type { TConfigDiffNode, TInstallConfigVersion } from '@/types'
import { configDiffToSections } from '../config-diff-utils'

export interface IInstallConfigVersionDetails extends IPanel {
  version: TInstallConfigVersion
  diff?: TConfigDiffNode
  isDiffLoading?: boolean
}

export const InstallConfigVersionDetails = ({
  version,
  diff,
  isDiffLoading,
  ...props
}: IInstallConfigVersionDetails) => {
  const sync = version?.install_config_sync
  const commit = sync?.vcs_connection_commit

  return (
    <Panel heading="Install config version" size="half" {...props}>
      <div className="flex items-center gap-2">
        <Status variant="badge" status={version?.status?.status ?? 'unknown'} />
        <Badge size="sm" theme={version?.created ? 'success' : 'info'}>
          {version?.created ? 'Created' : 'Updated'}
        </Badge>
      </div>

      <div className="grid grid-cols-2 gap-4">
        <LabeledValue label="Synced">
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
        <LabeledValue label="Triggered by">
          {sync?.triggered_by ?? 'unknown'}
        </LabeledValue>
        <LabeledValue label="Version">
          <ID>{version?.id}</ID>
        </LabeledValue>
        <LabeledValue label="File">
          {version?.file_path ? (
            <Text variant="subtext" family="mono">
              {version.file_path}
            </Text>
          ) : (
            <Icon variant="MinusIcon" />
          )}
        </LabeledValue>
      </div>

      {commit ? (
        <LabeledValue label="Commit">
          <span className="flex flex-col gap-1">
            {commit.message ? (
              <Text variant="body" weight="strong">
                {commit.message.split('\n')[0]?.trim()}
              </Text>
            ) : null}
            <span className="flex flex-wrap items-center gap-2">
              {commit.sha ? (
                <Badge size="sm" variant="code">
                  {commit.sha.slice(0, 8)}
                </Badge>
              ) : null}
              {commit.author_name ? (
                <Text variant="subtext" theme="neutral">
                  {commit.author_name}
                </Text>
              ) : null}
            </span>
          </span>
        </LabeledValue>
      ) : null}

      <Divider dividerWord="Changes" />

      {isDiffLoading && !diff ? (
        <Loading variant="large" />
      ) : diff ? (
        <ConfigDiffSections node={diff} />
      ) : (
        <Text variant="subtext" theme="neutral">
          No diff available for this version.
        </Text>
      )}
    </Panel>
  )
}

const ConfigDiffSections = ({ node }: { node: TConfigDiffNode }) => {
  const sections = configDiffToSections(node)

  if (sections.length === 0) {
    return (
      <Text variant="subtext" theme="neutral">
        No changes detected
      </Text>
    )
  }

  return (
    <DiffSections defaultOpen>
      {sections.map((section) => (
        <DiffSection
          key={section.id}
          title={section.title}
          description={section.description}
          operation={section.operation}
          before={section.before}
          after={section.after}
          language="toml"
          lineNumbers={false}
          search={false}
          defaultWrap
        />
      ))}
    </DiffSections>
  )
}
