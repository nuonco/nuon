import { Badge } from '@/components/common/Badge'
import { Button } from '@/components/common/Button'
import { ContextTooltip } from '@/components/common/ContextTooltip'
import { Text } from '@/components/common/Text'
import type { TRoleAssignment } from '@/utils/role-bindings'

// Lists show a few one-line roles; the full scopes and IDs live in the hover card
// and on the account's own access view.
const VISIBLE = 2

const byBreadth = (a: TRoleAssignment, b: TRoleAssignment) =>
  Number(b.summary === 'Org-wide') - Number(a.summary === 'Org-wide')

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

  const sorted = [...assignments].sort(byBreadth)
  // Showing "+1 more" in place of the last role would save nothing.
  const visible =
    sorted.length <= VISIBLE + 1 ? sorted : sorted.slice(0, VISIBLE)
  const hidden = sorted.length - visible.length

  const more = hidden ? (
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
      <Button
        type="button"
        variant="ghost"
        size="sm"
        aria-label={`Show all ${sorted.length} role assignments`}
      >
        +{hidden} more
      </Button>
    </ContextTooltip>
  ) : null

  return (
    <ul className="flex min-w-48 max-w-96 flex-col gap-1">
      {visible.map((assignment, index) => (
        <li
          key={assignment.key}
          className="flex min-w-0 flex-wrap items-center gap-x-1.5"
          title={scopeDetail(assignment)}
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
          {index === visible.length - 1 ? more : null}
        </li>
      ))}
    </ul>
  )
}
