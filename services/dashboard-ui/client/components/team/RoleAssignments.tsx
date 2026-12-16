import { Badge } from '@/components/common/Badge'
import { Button } from '@/components/common/Button'
import { ContextTooltip } from '@/components/common/ContextTooltip'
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
    <ContextTooltip
      title="Role assignments"
      showCount
      wrapItems
      width="w-80"
      maxHeight="max-h-72"
      position="bottom"
      items={sorted.map((assignment) => ({
        id: assignment.key,
        title: assignment.readOnly
          ? `${assignment.title} (System)`
          : assignment.title,
        subtitle: scopeDetail(assignment),
      }))}
    >
      {hidden ? (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          aria-label={`Show all ${sorted.length} role assignments`}
        >
          +{hidden} more
        </Button>
      ) : (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          aria-label="Show role assignment details"
        >
          <Icon variant="InfoIcon" />
        </Button>
      )}
    </ContextTooltip>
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
