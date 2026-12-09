import type { ReactNode } from 'react'
import { Badge } from '@/components/common/Badge'
import { Banner } from '@/components/common/Banner'
import { Card } from '@/components/common/Card'
import { ClickToCopyButton } from '@/components/common/ClickToCopy'
import { EmptyState } from '@/components/common/EmptyState'
import { Group } from '@/components/common/Group'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { Skeleton } from '@/components/common/Skeleton'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { CodeBlock } from '@/components/diffs/CodeBlock'
import { SectionHeader } from '@/components/layout/SectionHeader'
import { CustomStackTemplateURL } from '@/components/stacks/CustomStackTemplateURL'
import type { TInstallRole } from '@/lib/ctl-api/installs/get-latest-install-roles'
import type { TCustomNestedStack } from '@/types'
import { humanize } from '@/utils/string-utils'

export type TInstallNestedStack = {
  id: string
  name: string
  source: 'app config' | 'install override' | 'install only'
  stack: TCustomNestedStack
  type: 'runner' | 'vpc' | 'custom'
}

export interface IInstallStack {
  configAction?: ReactNode
  configError?: string
  configLoading?: boolean
  configVersion?: number
  nestedStacks: TInstallNestedStack[]
  outputs?: string
  outputsAction?: ReactNode
  outputsLoading?: boolean
  roles?: TInstallRole[]
  rolesHref?: string
  rolesLoading?: boolean
  stackName?: string
  stackType?: string
  versionsAction?: ReactNode
}

const sourceTheme = {
  'app config': 'neutral',
  'install override': 'info',
  'install only': 'success',
} as const

const StackRoles = ({
  roles,
  rolesHref,
  rolesLoading,
}: Pick<IInstallStack, 'roles' | 'rolesHref' | 'rolesLoading'>) => (
  <div className="flex flex-col gap-4">
    <SectionHeader
      title="Roles"
      description="Cloud roles the stack created for this install."
      actions={rolesHref ? <Link href={rolesHref}>View all roles</Link> : null}
    />
    {rolesLoading ? (
      <Card className="!p-4 !gap-3">
        <div className="flex items-center justify-between gap-3">
          <Text weight="strong" loading loadingWidth={18} />
          <Status loading />
        </div>
        <Text variant="subtext" family="mono" loading loadingWidth={48} />
      </Card>
    ) : roles?.length ? (
      <div className="flex flex-col gap-2">
        {roles.map((role) => (
          <Card key={role.id} className="!p-4 !gap-3">
            <div className="flex items-center justify-between gap-3 flex-wrap">
              <div className="flex items-center gap-2 min-w-0">
                {rolesHref ? (
                  <Link href={`${rolesHref}?panel=${role.id}`}>
                    <Text weight="strong">
                      {role.app_role_config?.display_name}
                    </Text>
                  </Link>
                ) : (
                  <Text weight="strong">
                    {role.app_role_config?.display_name}
                  </Text>
                )}
                <Badge size="sm">{humanize(role.app_role_config?.type)}</Badge>
              </div>
              <Status status={role.provisioned ? 'active' : 'inactive'}>
                {role.provisioned ? 'Provisioned' : 'Not provisioned'}
              </Status>
            </div>
            {role.role_id ? (
              <div className="flex items-start gap-1 min-w-0">
                <Text variant="subtext" family="mono" className="break-all">
                  {role.role_id}
                </Text>
                <ClickToCopyButton textToCopy={role.role_id} />
              </div>
            ) : (
              <Text variant="subtext" theme="neutral">
                No cloud ID yet
              </Text>
            )}
          </Card>
        ))}
      </div>
    ) : (
      <EmptyState
        variant="table"
        emptyTitle="No roles"
        emptyMessage="Roles appear here once the stack creates them in the cloud account."
      />
    )}
  </div>
)

export const InstallStack = ({
  configAction,
  configError,
  configLoading = false,
  configVersion,
  nestedStacks,
  outputs,
  outputsAction,
  outputsLoading = false,
  roles,
  rolesHref,
  rolesLoading = false,
  stackName,
  stackType,
  versionsAction,
}: IInstallStack) => (
  <div className="flex flex-col gap-6">
    <div className="flex flex-col gap-4">
      <SectionHeader
        title="Current stack"
        actions={
          <Group gap={2}>
            {versionsAction}
            {configAction}
          </Group>
        }
      />

      {configLoading ? (
        <Skeleton height="7rem" width="100%" />
      ) : configError ? (
        <Banner theme="error">{configError}</Banner>
      ) : stackName || stackType || configVersion ? (
        <Card className="!p-4">
          <div className="flex flex-wrap gap-x-8 gap-y-3">
            <LabeledValue label="Name">
              <Text variant="subtext" family="mono">
                {stackName}
              </Text>
            </LabeledValue>
            <LabeledValue label="Type">
              <Badge size="sm">{stackType}</Badge>
            </LabeledValue>
            <LabeledValue label="App config version">
              <Text variant="subtext" family="mono">
                {configVersion}
              </Text>
            </LabeledValue>
          </div>
        </Card>
      ) : (
        <EmptyState
          variant="table"
          emptyTitle="No stack config"
          emptyMessage="This install does not have a stack config."
        />
      )}
    </div>

    {!configLoading && !configError ? (
      <div className="flex flex-col gap-4">
        <SectionHeader
          title="Nested stacks"
          description="Templates included in the install stack."
        />
        {nestedStacks.length ? (
          <div className="flex flex-col gap-2">
            {nestedStacks.map((nestedStack) => (
              <Card key={nestedStack.id} className="!p-4 !gap-3">
                <div className="flex items-center justify-between gap-3 flex-wrap">
                  <div className="flex items-center gap-2 min-w-0">
                    <Text weight="strong" family="mono">
                      {nestedStack.name}
                    </Text>
                    <Badge size="sm">{nestedStack.type}</Badge>
                  </div>
                  <Badge size="sm" theme={sourceTheme[nestedStack.source]}>
                    {nestedStack.source}
                  </Badge>
                </div>
                <CustomStackTemplateURL stack={nestedStack.stack} />
              </Card>
            ))}
          </div>
        ) : (
          <EmptyState
            variant="table"
            emptyTitle="No nested stacks"
            emptyMessage="This stack config does not include nested stack templates."
          />
        )}
      </div>
    ) : null}

    {roles || rolesLoading ? (
      <StackRoles
        roles={roles}
        rolesHref={rolesHref}
        rolesLoading={rolesLoading}
      />
    ) : null}

    <div className="flex flex-col gap-4">
      <SectionHeader
        title="Outputs"
        description="Values from the last applied stack run."
        actions={outputsAction}
      />
      {outputsLoading && !outputs ? (
        <Skeleton height="12rem" width="100%" />
      ) : outputs ? (
        <CodeBlock
          value={outputs}
          language="json"
          filename="stack-outputs.json"
          copy
          maxHeight={480}
        />
      ) : (
        <EmptyState
          variant="table"
          emptyTitle="No outputs yet"
          emptyMessage="Outputs appear here once the stack has been applied in the cloud account."
        />
      )}
    </div>
  </div>
)
