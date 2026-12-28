import { useState } from 'react'
import { CheckboxFilterDropdown } from '@/components/common/CheckboxFilterDropdown'
import { SearchInput } from '@/components/common/SearchInput'
import { Text } from '@/components/common/Text'
import type { TInstallReconcileResource } from '@/types'
import {
  DRIFT_TYPES,
  isActionResource,
  isImageResource,
  type TDriftTypeKey,
} from './reconcile-utils'

type TResourceTypeFilter =
  | 'stack'
  | 'sandbox'
  | 'component'
  | 'image'
  | 'action'

const resourceType = (
  resource: TInstallReconcileResource
): TResourceTypeFilter => {
  if (isActionResource(resource)) return 'action'
  if (isImageResource(resource)) return 'image'
  if (resource.kind === 'stack') return 'stack'
  if (resource.kind === 'sandbox') return 'sandbox'
  return 'component'
}

export const useResourceFilters = (resources: TInstallReconcileResource[]) => {
  const [search, setSearch] = useState('')
  const [typeFilter, setTypeFilter] = useState<Set<string>>(new Set())
  const [driftFilter, setDriftFilter] = useState<Set<string>>(new Set())
  const actionsCount = resources.filter(isActionResource).length
  const imagesCount = resources.filter(isImageResource).length

  const matchesType = (resource: TInstallReconcileResource) =>
    !typeFilter.size || typeFilter.has(resourceType(resource))

  const matchesDrift = (resource: TInstallReconcileResource) => {
    if (!driftFilter.size) return true
    if (resource.kind === 'stack') return false
    return [...driftFilter].some((key) =>
      resource.drift_causes?.includes(key as TDriftTypeKey)
    )
  }

  const matchesSearch = (resource: TInstallReconcileResource) =>
    !search ||
    (resource.name ?? '').toLowerCase().includes(search.toLowerCase())

  const matchesSearchAndDropdowns = (resource: TInstallReconcileResource) =>
    matchesSearch(resource) && matchesDrift(resource)

  const isShownByTypeToggle = (resource: TInstallReconcileResource) =>
    matchesType(resource)

  const isVisible = (resource: TInstallReconcileResource) =>
    matchesType(resource) && matchesSearchAndDropdowns(resource)

  const visibleCount = resources.filter(isVisible).length
  const hasActiveSearchOrDropdown = Boolean(
    search || typeFilter.size || driftFilter.size
  )

  const typeOptions = [
    ...(resources.some((r) => r.kind === 'stack')
      ? [{ value: 'stack', label: 'Stack' }]
      : []),
    { value: 'sandbox', label: 'Sandbox' },
    { value: 'component', label: 'Component' },
    ...(imagesCount
      ? [{ value: 'image', label: `Image (${imagesCount})` }]
      : []),
    ...(actionsCount
      ? [{ value: 'action', label: `Action (${actionsCount})` }]
      : []),
  ]

  const filters = resources.length ? (
    <div
      className="flex flex-wrap items-center gap-3"
      data-testid="reconcile-filters"
    >
      <SearchInput
        aria-label="Search resources"
        placeholder="Search resources..."
        value={search}
        onChange={setSearch}
      />
      <CheckboxFilterDropdown
        id="reconcile-resource-type"
        label="Type"
        selected={typeFilter}
        onChange={setTypeFilter}
        options={typeOptions}
      />
      <CheckboxFilterDropdown
        id="reconcile-drift-type"
        label="Drift type"
        selected={driftFilter}
        onChange={setDriftFilter}
        options={DRIFT_TYPES.map(({ key, label }) => ({
          value: key,
          label,
        }))}
      />
      <Text variant="subtext" theme="neutral">
        {visibleCount} of {resources.length} resources · Filters only change
        visibility
      </Text>
    </div>
  ) : null
  return {
    filters,
    visibleCount,
    isVisible,
    hasActiveSearchOrDropdown,
    isShownByTypeToggle,
    matchesSearchAndDropdowns,
  }
}
