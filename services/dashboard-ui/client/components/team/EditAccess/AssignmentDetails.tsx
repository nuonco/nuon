import { Fragment, useId, useState } from 'react'
import { Badge } from '@/components/common/Badge'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Expand } from '@/components/common/Expand'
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

export function RoleCautions({
  risks,
  scopeWarning,
}: {
  risks: TRoleRisk[]
  scopeWarning?: string
}) {
  const id = useId()
  if (!risks.length && !scopeWarning) return null
  const groups = risksByDomain(risks)
  const list = risks.length ? (
    <dl className="grid grid-cols-1 gap-x-6 gap-y-1 sm:grid-cols-[minmax(0,11rem)_1fr] sm:gap-y-3">
      {groups.map((group) => (
        <Fragment key={group.domain}>
          {group.label ? (
            <dt className="pt-0.5 leading-[17px] not-first:mt-2 sm:not-first:mt-0">
              <Text variant="subtext" className="text-foreground/70">
                {group.label}
              </Text>
            </dt>
          ) : null}
          <dd
            className={cn('text-foreground', !group.label && 'sm:col-span-2')}
          >
            <ul className="flex flex-col gap-1.5 leading-5">
              {group.risks.map((risk) => (
                <li key={risk.code}>
                  <Tooltip tabIndex={0} tipContent={risk.sources.join(', ')}>
                    <Text className="!leading-5">{risk.description}</Text>
                  </Tooltip>
                </li>
              ))}
            </ul>
          </dd>
        </Fragment>
      ))}
    </dl>
  ) : null
  const labels = groups.flatMap((group) => group.label ?? [])
  const summary =
    labels.length > 3
      ? `${labels.slice(0, 3).join(' · ')} and ${labels.length - 3} more`
      : labels.join(' · ')
  return (
    <Banner theme="warn">
      <div className="flex flex-col gap-2">
        {scopeWarning ? (
          <Text
            weight={risks.length ? 'normal' : 'strong'}
            className={cn(risks.length && 'text-foreground')}
          >
            {scopeWarning}
          </Text>
        ) : null}
        {risks.length > 3 ? (
          <Expand
            id={id}
            isIconBeforeHeading
            className="group/cautions"
            headerClassName="-mx-2 -my-1 w-[calc(100%+1rem)] items-start rounded px-2 py-1 text-left"
            heading={
              <span className="flex flex-col items-start">
                <Text weight="strong">Sensitive actions ({risks.length})</Text>
                {summary ? (
                  <Text
                    variant="subtext"
                    className="text-foreground/70 group-[.is-expanded]/cautions:hidden"
                  >
                    {summary}
                  </Text>
                ) : null}
              </span>
            }
          >
            <div className="pt-3">{list}</div>
          </Expand>
        ) : risks.length ? (
          <>
            <Text weight="strong">Sensitive actions ({risks.length})</Text>
            {list}
          </>
        ) : null}
      </div>
    </Banner>
  )
}

export function PermissionDetails({ role }: { role?: TRoleDefinitionView }) {
  const operations = role?.assignment?.permission_details?.operations
  if (!role || !operations?.length) return null
  return (
    <PermissionsButton
      label={`View permissions (${operations.length})`}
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
  heading,
  note,
  operations,
  changes,
}: {
  label: string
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
      <Text variant="subtext" theme="brand">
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
