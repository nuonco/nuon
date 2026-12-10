import { useMemo, type HTMLAttributes } from 'react'
import type { TInstallStackVersion } from '@/types'
import { cn } from '@/utils/classnames'
import { STACK_DIFF_OPERATIONS, stackVersionDiff } from '@/lib/diffs/stack'
import { Card } from '@/components/common/Card'
import { ID } from '@/components/common/ID'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { usePlanDiffFilter } from './use-plan-diff-filter'
import { DiffSummary } from './DiffSummary'
import { DiffFilter } from './DiffFilter'
import { DiffSection } from './DiffSection'
import { DiffSections } from './DiffSections'
import { DiffEmptyState } from './DiffEmptyState'

export interface IStackDiff
  extends Omit<HTMLAttributes<HTMLDivElement>, 'children'> {
  applied?: TInstallStackVersion
  pending?: TInstallStackVersion
  loading?: boolean
  defaultOpen?: boolean
}

const TITLE = 'Stack changes'

const EmptyCard = ({
  heading,
  body,
  className,
  ...props
}: Omit<HTMLAttributes<HTMLDivElement>, 'children'> & {
  heading: string
  body: string
}) => (
  <Card className={cn('flex flex-col gap-3', className)} {...props}>
    <Text as="h2" variant="h3">
      {TITLE}
    </Text>
    <div className="rounded-lg bg-cool-grey-100 dark:bg-dark-grey-800 px-4 py-8 text-center">
      <Text as="p" variant="body" weight="strong">
        {heading}
      </Text>
      <Text as="p" variant="subtext" theme="neutral">
        {body}
      </Text>
    </div>
  </Card>
)

const VersionLabel = ({
  label,
  version,
}: {
  label: string
  version?: TInstallStackVersion
}) => (
  <span className="flex items-center gap-1.5">
    <Text variant="subtext" theme="neutral">
      {label}
    </Text>
    {version?.created_at ? (
      <Time variant="subtext" time={version.created_at} format="relative" />
    ) : (
      <Text variant="subtext" theme="neutral">
        none
      </Text>
    )}
    {version?.id ? <ID>{version.id}</ID> : null}
  </span>
)

export const StackDiff = ({
  applied,
  pending,
  loading = false,
  defaultOpen,
  className,
  ...props
}: IStackDiff) => {
  const group = useMemo(
    () => stackVersionDiff({ applied, pending }),
    [applied, pending]
  )
  const filter = usePlanDiffFilter(group.sections, STACK_DIFF_OPERATIONS)

  if (loading) {
    return (
      <Card className={cn('flex flex-col gap-3', className)} {...props}>
        <Text as="h2" variant="h3" loading loadingWidth={18}>
          {TITLE}
        </Text>
        <Text as="p" variant="body" loading loadingWidth={28}>
          Loading stack changes
        </Text>
      </Card>
    )
  }

  if (!pending) {
    return (
      <EmptyCard
        heading="No stack version to deploy"
        body="The latest stack version is already applied."
        className={className}
        {...props}
      />
    )
  }

  if (!group.sections.length) {
    return (
      <EmptyCard
        heading="No stack contents"
        body="Neither stack version has a template or variables to compare."
        className={className}
        {...props}
      />
    )
  }

  return (
    <Card className={cn('flex flex-col gap-3', className)} {...props}>
      <header className="flex flex-wrap items-start justify-between gap-3 px-1">
        <span className="flex min-w-0 flex-col gap-1">
          <Text as="h2" variant="h3">
            {group.title}
          </Text>
          <span className="flex flex-wrap items-center gap-2">
            <VersionLabel label="Applied" version={applied} />
            <Icon variant="ArrowRightIcon" size={12} />
            <VersionLabel label="To deploy" version={pending} />
          </span>
          {group.description ? (
            <Text variant="subtext" theme="neutral">
              {group.description}
            </Text>
          ) : null}
        </span>
        <DiffSummary
          summary={group.summary}
          operations={STACK_DIFF_OPERATIONS}
        />
      </header>

      <DiffSections
        defaultOpen={defaultOpen}
        toolbar={
          <DiffFilter
            title="stack changes"
            operations={filter.operations}
            selectedOperations={filter.selectedOperations}
            selectedCount={filter.selectedCount}
            totalCount={filter.totalCount}
            searchValue={filter.searchQuery}
            searchPlaceholder={group.searchPlaceholder}
            onSearchChange={filter.setSearchQuery}
            onOperationToggle={filter.toggleOperation}
            onOperationOnly={filter.onlyOperation}
            onReset={filter.reset}
          />
        }
      >
        {filter.filteredSections.length ? (
          filter.filteredSections.map((section) => (
            <DiffSection
              key={section.id}
              title={section.title}
              description={section.description}
              operation={section.operation}
              before={section.before}
              after={section.after}
              language={section.language}
              filename={section.filename}
              note={section.note}
            />
          ))
        ) : (
          <DiffEmptyState />
        )}
      </DiffSections>
    </Card>
  )
}
