import type { ReactNode } from 'react'
import { ChangeCountSummary } from '@/components/approvals/plan-diffs/ChangeCountSummary'
import {
  type DiffChangeKind,
  type DiffEntityEntry,
  type DiffFieldEntry,
  type DiffSectionData,
} from '@/components/approvals/plan-diffs/app-config/AppConfigDiff'
import type { TBuildMeta } from '@/components/branches/BranchOverview/changed-builds'
import { EmptyState } from '@/components/common/EmptyState'
import { Text } from '@/components/common/Text'
import { AppConfigDiff } from '@/components/diffs/plan-diff-switch'
import type {
  TBranchRunComparisonConfigDiff,
  TBranchRunComparisonConfigDiffEntry,
} from '@/lib'
import type { TCompositeError } from '@/types'
import { cn } from '@/utils/classnames'
import {
  configDiagnosticLines,
  isConfigValidationError,
} from './config-diagnostics'
import { ConfigParseFailure } from './ConfigParseFailure'

const GROUPED_SECTIONS = new Set([
  'Components',
  'Actions',
  'Runbooks',
  'Install inputs',
  'Secrets',
  'Policies',
  'Permissions',
])

const SECTION_KEYS: Record<string, string> = {
  Components: 'components',
  Actions: 'actions',
  Runbooks: 'runbooks',
  'Install inputs': 'inputs',
  Secrets: 'secrets',
  Policies: 'policies',
  Sandbox: 'sandbox',
  Runner: 'runner',
  Permissions: 'permissions',
  Stack: 'stack',
  'Break glass': 'break_glass',
  'Operation roles': 'operation_roles',
}

const entryField = (
  entry: TBranchRunComparisonConfigDiffEntry
): DiffFieldEntry => {
  if (entry.description) {
    return { key: entry.name, op: entry.op, diff: entry.description }
  }
  if (entry.file) {
    return { key: 'file', op: entry.op, diff: entry.file }
  }
  return {
    key: 'change',
    op: entry.op || 'change',
    diff: 'Configuration changed',
  }
}

export function summarySectionsFromComparisonConfigDiff(
  content?: TBranchRunComparisonConfigDiff | null
): DiffSectionData[] {
  if (!content?.sections?.length) return []

  return content.sections.map((sec) => {
    const grouped = GROUPED_SECTIONS.has(sec.name)
    const entities = grouped
      ? sec.entries.map((e) => ({
          name: e.name,
          op: (e.op as 'add' | 'remove' | 'change') || 'change',
          fields: e.description
            ? [{ key: 'change', op: e.op, diff: e.description }]
            : e.source_changed
              ? [{ key: 'source', op: 'change', diff: 'source files changed' }]
              : [
                  {
                    key: 'change',
                    op: e.op || 'change',
                    diff: 'Configuration changed',
                  },
                ],
        }))
      : []

    return {
      name: sec.name,
      sectionKey:
        SECTION_KEYS[sec.name] ?? sec.name.toLowerCase().replace(/\s+/g, '_'),
      additions: sec.additions,
      removals: sec.removals,
      changed: sec.changed,
      grouped,
      entities,
      fields: !grouped ? sec.entries.map(entryField) : [],
    }
  })
}

const kindsForReason = (reason?: string): DiffChangeKind[] => {
  if (reason === 'source_changed') return ['source']
  if (reason === 'config_changed') return ['config']
  if (reason === 'source_and_config') return ['source', 'config']
  return []
}

const orderedKinds = (kinds: Set<DiffChangeKind>): DiffChangeKind[] => {
  const out: DiffChangeKind[] = []
  if (kinds.has('source')) out.push('source')
  if (kinds.has('config')) out.push('config')
  return out
}

const isSourceOnlyEntity = (entity: DiffEntityEntry) =>
  entity.fields.length > 0 &&
  entity.fields.every((field) => field.key === 'source')

const isSandboxBuild = (build: TBuildMeta) =>
  build.component_type === 'sandbox' || build.component_id === 'sandbox'

export function withBuildChangeKinds(
  sections: DiffSectionData[],
  builds: TBuildMeta[] = []
): DiffSectionData[] {
  const byName = new Map<string, Set<DiffChangeKind>>()
  for (const build of builds) {
    if (isSandboxBuild(build)) continue
    const kinds = kindsForReason(build.change_reason)
    if (kinds.length === 0) continue
    const name = build.component_name || build.component_id
    if (!name) continue
    const set = byName.get(name) ?? new Set<DiffChangeKind>()
    for (const kind of kinds) set.add(kind)
    byName.set(name, set)
  }

  const next = sections.map((section) => ({
    ...section,
    entities: section.entities.map((entity) => ({ ...entity })),
  }))

  let components = next.find((section) => section.sectionKey === 'components')
  if (!components && byName.size > 0) {
    components = {
      name: 'Components',
      sectionKey: 'components',
      additions: 0,
      removals: 0,
      changed: 0,
      grouped: true,
      entities: [],
      fields: [],
    }
    next.unshift(components)
  }
  if (!components) return next

  const seen = new Set<string>()
  components.entities = components.entities.map((entity) => {
    seen.add(entity.name)
    const kinds = new Set<DiffChangeKind>()
    if (isSourceOnlyEntity(entity)) kinds.add('source')
    else kinds.add('config')
    for (const kind of byName.get(entity.name) ?? []) kinds.add(kind)
    return { ...entity, changeKinds: orderedKinds(kinds) }
  })

  for (const [name, kinds] of byName) {
    if (seen.has(name)) continue
    components.entities.push({
      name,
      op: 'change',
      changeKinds: orderedKinds(kinds),
      fields: [],
    })
    components.changed += 1
  }

  return next
}

export function overlaySectionDetail(
  summary: DiffSectionData[],
  detailed: DiffSectionData[]
): DiffSectionData[] {
  if (!detailed.length) return summary
  const byKey = new Map(
    detailed.map((section) => [section.sectionKey, section])
  )
  return summary.map((section) => {
    const detail = byKey.get(section.sectionKey)
    if (section.grouped) {
      if (!detail?.entities.length) return section
      const detailByName = new Map(
        detail.entities.map((entity) => [entity.name, entity])
      )
      return {
        ...section,
        entities: section.entities.map((entity) => {
          const match = detailByName.get(entity.name)
          return match
            ? {
                ...entity,
                componentType: entity.componentType ?? match.componentType,
                fields: match.fields,
                files: match.files,
                content: match.content,
              }
            : entity
        }),
      }
    }
    if (!detail?.content && !detail?.fields.length && !detail?.files?.length) {
      return section
    }
    return {
      ...section,
      fields: detail.fields,
      files: detail.files,
      content: detail.content,
    }
  })
}

export interface IBranchRunChangesSummary {
  sections: DiffSectionData[]
  summary: { added: number; changed: number; removed: number } | null
  loading?: boolean
  className?: string
  title?: string
  headerAction?: ReactNode
  isPending?: boolean
  configError?: TCompositeError
  bare?: boolean
}

export const BranchRunChangesSummary = ({
  sections: visibleSections,
  summary,
  loading = false,
  className,
  title = 'Config Changes',
  headerAction,
  isPending,
  configError,
  bare = false,
}: IBranchRunChangesSummary) => {
  const showPending = isPending && visibleSections.length === 0
  const showConfigError =
    isConfigValidationError(configError) &&
    !showPending &&
    visibleSections.length === 0

  if (showConfigError) {
    return (
      <ConfigParseFailure
        className={className}
        headerAction={headerAction}
        lines={configDiagnosticLines(configError)}
      />
    )
  }

  const changes = (
    <div
      className={
        bare
          ? 'max-h-[70vh] overflow-y-auto'
          : 'border-t max-h-[70vh] overflow-y-auto'
      }
    >
      {showPending ? (
        <div className="px-4 py-6 text-center">
          <EmptyState
            emptyTitle="Calculating config diff"
            emptyMessage="Changes appear after the app config builds."
            variant="diagram"
            size="sm"
          />
        </div>
      ) : (
        <AppConfigDiff
          sections={visibleSections}
          summary={null}
          isLoading={loading}
          defaultSectionsOpen={false}
          embedded
        />
      )}
    </div>
  )

  if (bare) return <div className={className}>{changes}</div>

  return (
    <section
      className={cn(
        'border rounded-xl bg-white dark:bg-dark-grey-900 shadow-sm overflow-hidden min-w-0',
        className
      )}
    >
      <header className="flex items-center justify-between gap-3 px-5 py-4">
        <Text variant="h3" weight="strong">
          {title}
        </Text>
        <div className="flex items-center gap-3">
          {showPending ? (
            <Text variant="subtext" theme="neutral">
              Pending
            </Text>
          ) : !loading ? (
            <ChangeCountSummary
              added={summary?.added ?? 0}
              updated={summary?.changed ?? 0}
              removed={summary?.removed ?? 0}
              emptyText="No changes"
            />
          ) : null}
          {headerAction}
        </div>
      </header>
      {changes}
    </section>
  )
}
