import { useId, useState } from 'react'
import { Banner } from '@/components/common/Banner'
import { Expand } from '@/components/common/Expand'
import { Icon } from '@/components/common/Icon'
import { SearchInput } from '@/components/common/SearchInput'
import { Text } from '@/components/common/Text'
import { Tooltip } from '@/components/common/Tooltip'
import type { TRoleDefinitionView } from '@/types'
import {
  operationsByDomain,
  scopeSummary,
  type TAccessScope,
  type TRoleRisk,
  type TOperationDefinition,
} from '@/utils/access-draft'

export const ScopeText = ({
  scope,
  prominent = false,
}: {
  scope: TAccessScope
  prominent?: boolean
}) => {
  const { label, id } = scopeSummary(scope)
  return (
    <Text
      variant={prominent ? 'h3' : 'subtext'}
      weight={prominent ? 'strong' : 'normal'}
      theme={prominent ? 'default' : 'neutral'}
      className="break-words"
    >
      {label}
      {id ? (
        <Text
          family="mono"
          variant="subtext"
          theme="neutral"
          className="ml-2 break-all"
        >
          {id}
        </Text>
      ) : null}
    </Text>
  )
}

export function RoleCautions({
  risks,
  scopeWarning,
  expanded = false,
}: {
  risks: TRoleRisk[]
  scopeWarning?: string
  expanded?: boolean
}) {
  const id = useId()
  if (!risks.length && !scopeWarning) return null
  const list = risks.length ? (
    <ul
      className={
        risks.length > 1 ? 'flex flex-col gap-1 list-disc pl-4' : 'list-none'
      }
    >
      {risks.map((risk) => (
        <li key={risk.code}>
          <Tooltip tabIndex={0} tipContent={risk.sources.join(', ')}>
            <Text>{risk.description}</Text>
          </Tooltip>
        </li>
      ))}
    </ul>
  ) : null
  return (
    <Banner theme="warn">
      <div className="flex flex-col gap-2">
        {scopeWarning ? <Text weight="strong">{scopeWarning}</Text> : null}
        {risks.length > 3 ? (
          <Expand
            id={id}
            isOpen={expanded}
            isIconBeforeHeading
            headerClassName="px-0 py-0"
            heading={
              <Text weight="strong">Sensitive actions ({risks.length})</Text>
            }
          >
            <div className="pt-2">{list}</div>
          </Expand>
        ) : (
          list
        )}
      </div>
    </Banner>
  )
}

export function PermissionDetails({ role }: { role?: TRoleDefinitionView }) {
  const id = useId()
  const operations = role?.assignment?.permission_details?.operations
  if (!operations?.length) return null
  return (
    <Expand
      id={id}
      isIconBeforeHeading
      heading={
        <Text variant="subtext" theme="brand">
          View permissions ({operations.length})
        </Text>
      }
    >
      <PermissionList key={role?.id} operations={operations} />
    </Expand>
  )
}

function PermissionList({
  operations,
}: {
  operations: TOperationDefinition[]
}) {
  const [query, setQuery] = useState('')
  const groups = operationsByDomain(operations, query)
  return (
    <div className="flex flex-col gap-2">
      <SearchInput
        aria-label="Search permissions"
        placeholder="Search by name, ID, or description"
        labelClassName="w-full"
        className="w-full md:min-w-0"
        value={query}
        onChange={setQuery}
      />
      {!groups.length ? (
        <div role="status">
          <Text theme="neutral">No matching permissions</Text>
        </div>
      ) : null}
      <div key={query} className="flex max-h-80 flex-col gap-4 overflow-auto">
        {groups.map((group) => (
          <section key={group.domain} className="flex flex-col gap-1">
            {group.label ? (
              <Text
                role="heading"
                aria-level={3}
                variant="label"
                theme="neutral"
                weight="strong"
                className="sticky top-0 bg-background py-1"
              >
                {group.label} ({group.operations.length})
              </Text>
            ) : null}
            <ul className="divide-y">
              {group.operations.map((op) => (
                <li key={op.id} className="flex flex-col gap-1 py-2">
                  <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
                    <Text weight="strong">{op.title || op.id}</Text>
                    <Text
                      family="mono"
                      variant="subtext"
                      theme="neutral"
                      className="break-all"
                    >
                      {op.id}
                    </Text>
                  </div>
                  {op.description ? (
                    <Text variant="subtext" theme="neutral">
                      {op.description}
                    </Text>
                  ) : null}
                  {op.cautions?.map((caution) => (
                    <Text
                      key={caution.code}
                      flex
                      variant="subtext"
                      theme="warn"
                      className="gap-1"
                    >
                      <Icon variant="WarningIcon" />
                      {caution.description}
                    </Text>
                  ))}
                </li>
              ))}
            </ul>
          </section>
        ))}
      </div>
    </div>
  )
}

export function RoleSummary({ role }: { role: TRoleDefinitionView }) {
  const presentation = role.assignment?.presentation
  const exclusions = presentation?.exclusions ?? []
  return (
    <div className="flex flex-col gap-2">
      <Text weight="strong">{role.title}</Text>
      <Text>{presentation?.summary || role.description}</Text>
      {exclusions.length ? (
        <div className="flex flex-col gap-1">
          <Text variant="subtext" theme="neutral" weight="strong">
            Doesn’t include
          </Text>
          <ul className="flex flex-col gap-1">
            {exclusions.map((item) => (
              <li key={item}>
                <Text flex variant="subtext" theme="neutral" className="gap-2">
                  <Icon variant="MinusIcon" />
                  {item}
                </Text>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </div>
  )
}
