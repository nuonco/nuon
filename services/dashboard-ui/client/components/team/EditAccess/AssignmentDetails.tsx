import { useId } from 'react'
import { Expand } from '@/components/common/Expand'
import { Text } from '@/components/common/Text'
import type { TRoleDefinitionView } from '@/types'
import { scopeSummary, type TAccessScope } from '@/utils/access-draft'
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
      <ul className="max-h-64 overflow-auto divide-y">
        {operations.map((op) => (
          <li key={op.id} className="flex flex-col gap-1 py-2">
            <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
              <Text weight="strong">{op.title}</Text>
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
          </li>
        ))}
      </ul>
    </Expand>
  )
}
