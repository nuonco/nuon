import { Badge } from '@/components/common/Badge'
import { ClickToCopy } from '@/components/common/ClickToCopy'
import { Text } from '@/components/common/Text'
import type { TRoleAssignment } from '@/utils/role-bindings'

export const RoleAssignments = ({
  assignments,
}: {
  assignments: TRoleAssignment[]
}) =>
  assignments.length ? (
    <ul className="flex min-w-48 max-w-96 flex-col gap-3">
      {assignments.map((assignment) => (
        <li key={assignment.key} className="flex flex-col gap-1">
          <div className="flex flex-wrap items-center gap-2">
            <Text variant="body" className="break-words">
              {assignment.title}
            </Text>
            {assignment.readOnly ? (
              <Badge size="sm" theme="default">
                System · Not editable
              </Badge>
            ) : null}
          </div>
          <Text variant="subtext" theme="neutral">
            {assignment.scope}
          </Text>
          {assignment.scopeId ? (
            <Text
              variant="subtext"
              family="mono"
              theme="neutral"
              className="break-all"
            >
              <ClickToCopy>{assignment.scopeId}</ClickToCopy>
            </Text>
          ) : null}
        </li>
      ))}
    </ul>
  ) : (
    <Text variant="body" theme="neutral">
      No role assignments
    </Text>
  )
