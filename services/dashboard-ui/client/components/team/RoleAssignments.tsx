import { useId } from 'react'
import { Badge } from '@/components/common/Badge'
import { Dropdown } from '@/components/common/Dropdown'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import type { TRoleAssignment } from '@/utils/role-bindings'

// Lists show at most two one-line roles; every scope and ID lives in the details
// card and on the account's own access view.
const VISIBLE = 2

const scopeDetail = (assignment: TRoleAssignment) =>
  assignment.scopeId
    ? `${assignment.scope} · ${assignment.scopeId}`
    : assignment.scope

export const RoleAssignments = ({
  assignments,
}: {
  assignments: TRoleAssignment[]
}) => {
  const id = useId()
  if (!assignments.length) {
    return (
      <Text variant="body" theme="neutral">
        No role assignments
      </Text>
    )
  }

  const sorted = [...assignments].sort((a, b) => a.rank - b.rank)
  const visible = sorted.slice(0, VISIBLE)
  const hidden = sorted.length - visible.length
  // Lists leave resource IDs out, so any row with one also gets the details card.
  const hasDetails = hidden > 0 || visible.some((a) => a.scopeId && a.rank > 1)

  const details = hasDetails ? (
    <Dropdown
      id={`assignments-${id}`}
      variant="ghost"
      size="sm"
      hideIcon
      aria-label={
        hidden
          ? `Show all ${sorted.length} role assignments`
          : 'Show role assignment details'
      }
      buttonText={hidden ? `+${hidden} more` : <Icon variant="InfoIcon" />}
    >
      <div className="w-72 max-w-full">
        <div className="flex justify-between border-b px-3 py-2">
          <Text variant="subtext" weight="strong">
            Role assignments
          </Text>
          <Text variant="subtext" theme="neutral">
            {sorted.length}
          </Text>
        </div>
        <div
          tabIndex={0}
          role="region"
          aria-label="Role assignments"
          className="max-h-72 overflow-y-auto divide-y"
        >
          {sorted.map((assignment) => (
            <div
              key={assignment.key}
              className="flex flex-col gap-1 px-3 py-2 whitespace-normal break-all"
            >
              <Text variant="label" weight="strong">
                {assignment.title}
                {assignment.readOnly ? ' (System)' : ''}
              </Text>
              <Text variant="label" theme="neutral">
                {scopeDetail(assignment)}
              </Text>
            </div>
          ))}
        </div>
      </div>
    </Dropdown>
  ) : null

  return (
    <ul className="flex min-w-48 max-w-96 flex-col gap-1">
      {visible.map((assignment, index) => (
        <li
          key={assignment.key}
          className="flex min-w-0 flex-wrap items-center gap-x-1.5"
        >
          <Text variant="body">{assignment.title}</Text>
          <Text variant="body" theme="neutral">
            · {assignment.summary}
          </Text>
          {assignment.readOnly ? (
            <Badge size="sm" theme="default">
              System
            </Badge>
          ) : null}
          {index === visible.length - 1 ? details : null}
        </li>
      ))}
    </ul>
  )
}
