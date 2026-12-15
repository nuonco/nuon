import { Fragment, useState } from 'react'
import { Badge } from '@/components/common/Badge'
import { Button } from '@/components/common/Button'
import { Card } from '@/components/common/Card'
import { Icon } from '@/components/common/Icon'
import { SearchInput } from '@/components/common/SearchInput'
import { Text } from '@/components/common/Text'
import { Tooltip } from '@/components/common/Tooltip'
import { Modal } from '@/components/surfaces/Modal'
import { useSurfaces } from '@/hooks/use-surfaces'
import type { TRoleDefinitionView } from '@/types'
import { cn } from '@/utils/classnames'
import {
  operationsByDomain,
  risksByDomain,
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
      variant={prominent ? 'body' : 'subtext'}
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

export function PermissionDetails({
  role,
  compact = false,
}: {
  role?: TRoleDefinitionView
  compact?: boolean
}) {
  const operations = role?.assignment?.permission_details?.operations
  if (!role || !operations?.length) return null
  return (
    <PermissionsButton
      label={`View all ${operations.length} permissions`}
      icon="ListChecksIcon"
      compact={compact}
      heading={`${role.title} permissions (${operations.length})`}
      operations={operations}
    />
  )
}

export function PermissionChanges({
  from,
  to,
  added,
  removed,
}: {
  from: string
  to: string
  added: TOperationDefinition[]
  removed: TOperationDefinition[]
}) {
  const changes = Object.fromEntries([
    ...added.map((op) => [op.id, 'added'] as const),
    ...removed.map((op) => [op.id, 'removed'] as const),
  ])
  return (
    <PermissionsButton
      label={`View permission changes (${added.length} added, ${removed.length} removed)`}
      heading={`Permission changes: ${from} → ${to}`}
      note="This compares the two roles. Other assignments may grant the same permissions."
      operations={[...added, ...removed]}
      changes={changes}
    />
  )
}

function PermissionsButton({
  label,
  icon = 'ListIcon',
  compact = false,
  heading,
  note,
  operations,
  changes,
}: {
  label: string
  icon?: 'ListIcon' | 'ListChecksIcon'
  compact?: boolean
  heading: string
  note?: string
  operations: TOperationDefinition[]
  changes?: Record<string, 'added' | 'removed'>
}) {
  const { addModal } = useSurfaces()
  return (
    <Button
      type="button"
      variant="ghost"
      size="xs"
      className="w-fit"
      onClick={() =>
        addModal(
          <Modal size="lg" showFooter={false} heading={heading}>
            {note ? (
              <Text variant="subtext" theme="neutral">
                {note}
              </Text>
            ) : null}
            <PermissionList operations={operations} changes={changes} />
          </Modal>
        )
      }
    >
      <Text
        flex
        theme="brand"
        variant={compact ? 'subtext' : 'body'}
        className="gap-1.5"
      >
        <Icon variant={icon} />
        {label}
      </Text>
    </Button>
  )
}

function PermissionList({
  operations,
  changes,
}: {
  operations: TOperationDefinition[]
  changes?: Record<string, 'added' | 'removed'>
}) {
  const [query, setQuery] = useState('')
  const groups = operationsByDomain(operations, query)
  return (
    <div className="flex flex-col overflow-hidden rounded-md border">
      <div className="border-b p-2">
        <SearchInput
          aria-label="Search permissions"
          placeholder="Search by name, ID, or description"
          labelClassName="w-full"
          className="h-8 w-full py-1 md:min-w-0"
          value={query}
          onChange={setQuery}
        />
      </div>
      {!groups.length ? (
        <div role="status" className="p-3">
          <Text theme="neutral">No matching permissions</Text>
        </div>
      ) : null}
      <div
        key={query}
        className="flex max-h-[55vh] flex-col gap-4 overflow-auto px-3 pb-2"
      >
        {groups.map((group) => (
          <section key={group.domain} className="flex flex-col gap-1">
            {group.label ? (
              <Text
                role="heading"
                aria-level={3}
                weight="strong"
                className="sticky top-0 z-[1] border-b bg-background py-2"
              >
                {group.label} ({group.operations.length})
              </Text>
            ) : null}
            <ul className="divide-y">
              {group.operations.map((op) => (
                <li key={op.id} className="flex flex-col gap-0.5 py-2">
                  <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                    <Text>{op.title || op.id}</Text>
                    {op.id && changes?.[op.id] ? (
                      <Badge
                        size="xs"
                        theme={changes[op.id] === 'added' ? 'success' : 'error'}
                      >
                        {changes[op.id] === 'added' ? 'Added' : 'Removed'}
                      </Badge>
                    ) : null}
                    {op.cautions?.length ? (
                      <Tooltip
                        tabIndex={0}
                        aria-label={op.cautions
                          .map((caution) => caution.description)
                          .join(' ')}
                        tipContentClassName="max-w-64 whitespace-normal"
                        tipContent={op.cautions.map((caution) => (
                          <Text key={caution.code} variant="subtext">
                            {caution.description}
                          </Text>
                        ))}
                      >
                        <Text flex theme="warn">
                          <Icon variant="WarningIcon" />
                        </Text>
                      </Tooltip>
                    ) : null}
                    <Text
                      family="mono"
                      variant="label"
                      theme="neutral"
                      className="ml-auto break-all opacity-70"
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
          </section>
        ))}
      </div>
    </div>
  )
}

function CautionItems({ risks }: { risks: TRoleRisk[] }) {
  return (
    <ul className="flex flex-col gap-1.5 leading-5">
      {risks.map((risk) => (
        <li key={risk.code}>
          <Tooltip tabIndex={0} tipContent={risk.sources.join(', ')}>
            <Text className="!leading-5">{risk.description}</Text>
          </Tooltip>
        </li>
      ))}
    </ul>
  )
}

// Rows that qualify a role: a wider scope, its sensitive actions grouped
// by domain, and what it leaves out. Shared by the role step's details
// card and the review step.
export function AccessNotes({
  risks,
  exclusions = [],
  scopeWarning,
}: {
  risks: TRoleRisk[]
  exclusions?: string[]
  scopeWarning?: string
}) {
  const [showAllRisks, setShowAllRisks] = useState(false)
  if (!risks.length && !exclusions.length && !scopeWarning) return null
  const visible = showAllRisks ? risks.length : Math.min(risks.length, 3)
  const shownGroups = risksByDomain(
    risksByDomain(risks)
      .flatMap((group) => group.risks)
      .slice(0, visible)
  )
  const hidden = risks.length - visible
  return (
    <dl className="grid grid-cols-1 gap-x-4 gap-y-1 sm:grid-cols-[6.5rem_minmax(0,11rem)_1fr] sm:gap-y-4">
      {scopeWarning ? (
        <>
          <dt>
            <Text flex theme="warn" weight="strong" className="gap-1.5">
              <Icon variant="ArrowsOutIcon" />
              Scope
            </Text>
          </dt>
          <dd className="max-sm:mb-3 sm:col-span-2">
            <Text className="!leading-5">{scopeWarning}</Text>
          </dd>
        </>
      ) : null}
      {risks.length ? (
        <>
          <dt>
            <Text flex theme="warn" weight="strong" className="gap-1.5">
              <Icon variant="WarningIcon" />
              Sensitive
            </Text>
          </dt>
          <dd className="grid grid-cols-1 gap-x-4 gap-y-1.5 max-sm:mb-3 sm:col-span-2 sm:grid-cols-subgrid">
            {shownGroups.map((group) => (
              <Fragment key={group.domain}>
                <Text
                  variant="subtext"
                  theme="neutral"
                  className={cn(
                    'pt-0.5 leading-[17px] max-sm:not-first:mt-1.5',
                    !group.label && 'max-sm:hidden'
                  )}
                >
                  {group.label}
                </Text>
                <CautionItems risks={group.risks} />
              </Fragment>
            ))}
            {risks.length > 3 ? (
              <Button
                type="button"
                variant="ghost"
                size="xs"
                className="w-fit sm:col-start-2"
                onClick={() => setShowAllRisks(!showAllRisks)}
              >
                <Text variant="subtext" theme="brand">
                  {hidden ? `Show ${hidden} more` : 'Show fewer'}
                </Text>
              </Button>
            ) : null}
          </dd>
        </>
      ) : null}
      {exclusions.length ? (
        <>
          <dt>
            <Text flex theme="neutral" weight="strong" className="gap-1.5">
              <Icon variant="MinusCircleIcon" />
              Excludes
            </Text>
          </dt>
          <dd className="sm:col-start-3">
            <ul className="flex flex-col gap-1.5 leading-5">
              {exclusions.map((item) => (
                <li key={item}>
                  <Text className="!leading-5">{item}</Text>
                </li>
              ))}
            </ul>
          </dd>
        </>
      ) : null}
    </dl>
  )
}

// The selected role's details in the role step: what it does, its
// sensitive actions and what it leaves out, as rows of one card.
export function RoleDetails({
  role,
  risks,
  scope,
}: {
  role: TRoleDefinitionView
  risks: TRoleRisk[]
  scope?: string
}) {
  const presentation = role.assignment?.presentation
  const exclusions = presentation?.exclusions ?? []
  return (
    <Card className="!gap-4 !p-4">
      <div className="flex flex-col gap-1">
        <div className="flex flex-wrap items-center justify-between gap-x-4">
          <Text weight="strong">
            {role.title}
            {scope ? (
              <Text theme="neutral" weight="normal">
                {' '}
                · {scope}
              </Text>
            ) : null}
          </Text>
          <PermissionDetails role={role} compact />
        </div>
        <Text>{presentation?.summary || role.description}</Text>
      </div>
      {risks.length || exclusions.length ? (
        <>
          <hr className="-mx-4" />
          <AccessNotes risks={risks} exclusions={exclusions} />
        </>
      ) : null}
    </Card>
  )
}
