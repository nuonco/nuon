import { useState } from 'react'
import { CheckboxInput } from '@/components/common/form/CheckboxInput'
import { RadioFilterDropdown } from '@/components/common/RadioFilterDropdown'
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

export const useResourceFilters = (resources: TInstallReconcileResource[]) => {
  const [search, setSearch] = useState('')
  const [typeFilter, setTypeFilter] = useState<TResourceTypeFilter>()
  const [driftFilter, setDriftFilter] = useState<TDriftTypeKey>()
  const [showActions, setShowActions] = useState(false)
  const [showImages, setShowImages] = useState(false)
  const actionsCount = resources.filter(isActionResource).length
  const imagesCount = resources.filter(isImageResource).length

  const isShownByTypeToggle = (resource: TInstallReconcileResource) =>
    isActionResource(resource)
      ? showActions
      : isImageResource(resource)
        ? showImages
        : true

  const matchesSearchAndDropdowns = (resource: TInstallReconcileResource) => {
    if (
      (typeFilter === 'sandbox' || typeFilter === 'stack') &&
      resource.kind !== typeFilter
    )
      return false
    if (
      typeFilter === 'component' &&
      (resource.kind !== 'component' || isActionResource(resource))
    ) {
      return false
    }
    if (typeFilter === 'image' && !isImageResource(resource)) return false
    if (typeFilter === 'action' && !isActionResource(resource)) return false
    if (
      driftFilter &&
      (resource.kind === 'stack' ||
        !resource.drift_causes?.includes(driftFilter))
    ) {
      return false
    }
    if (
      search &&
      !(resource.name ?? '').toLowerCase().includes(search.toLowerCase())
    ) {
      return false
    }
    return true
  }

  const isVisible = (resource: TInstallReconcileResource) =>
    isShownByTypeToggle(resource) && matchesSearchAndDropdowns(resource)

  const visibleCount = resources.filter(isVisible).length
  const hasActiveSearchOrDropdown = Boolean(search || typeFilter || driftFilter)

  const typeOptions = [
    ...(resources.some((r) => r.kind === 'stack')
      ? [{ value: 'stack', label: 'Stack' }]
      : []),
    { value: 'sandbox', label: 'Sandbox' },
    { value: 'component', label: 'Component' },
    ...(showImages ? [{ value: 'image', label: 'Image' }] : []),
    ...(showActions ? [{ value: 'action', label: 'Action' }] : []),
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
      <RadioFilterDropdown
        id="reconcile-resource-type"
        label="Type"
        selected={typeFilter}
        onChange={(value) =>
          setTypeFilter(value as TResourceTypeFilter | undefined)
        }
        options={typeOptions}
      />
      <RadioFilterDropdown
        id="reconcile-drift-type"
        label="Drift type"
        selected={driftFilter}
        onChange={(value) => setDriftFilter(value as TDriftTypeKey | undefined)}
        options={DRIFT_TYPES.map(({ key, label }) => ({
          value: key,
          label,
        }))}
      />
      {imagesCount ? (
        <CheckboxInput
          name="reconcile-show-images"
          labelProps={{
            labelText: `Images (${imagesCount})`,
            labelTextProps: { variant: 'subtext' },
          }}
          checked={showImages}
          onChange={(event) => {
            const checked = event.target.checked
            setShowImages(checked)
            if (!checked && typeFilter === 'image') {
              setTypeFilter(undefined)
            }
          }}
        />
      ) : null}
      {actionsCount ? (
        <CheckboxInput
          name="reconcile-show-actions"
          labelProps={{
            labelText: `Actions (${actionsCount})`,
            labelTextProps: { variant: 'subtext' },
          }}
          checked={showActions}
          onChange={(event) => {
            const checked = event.target.checked
            setShowActions(checked)
            if (!checked && typeFilter === 'action') {
              setTypeFilter(undefined)
            }
          }}
        />
      ) : null}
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
