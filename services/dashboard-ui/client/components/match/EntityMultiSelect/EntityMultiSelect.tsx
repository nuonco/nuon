import { Badge } from '@/components/common/Badge'
import { Icon } from '@/components/common/Icon'
import { SearchInput } from '@/components/common/SearchInput'
import { Text } from '@/components/common/Text'
import { cn } from '@/utils/classnames'
import { TARGET_KIND_LABELS_PLURAL, type TargetKind } from '../types'

export const PAGE_LIMIT = 50

export interface EntityOption {
  id: string
  name: string
}

export const EntityMultiSelect = ({
  kind,
  needsApp,
  selectedIds,
  onChange,
  disabled,
  search,
  onSearchChange,
  onSearchClear,
  results,
  isLoading,
  resolvedNames,
}: {
  kind: TargetKind
  needsApp: boolean
  selectedIds: string[]
  onChange: (next: string[]) => void
  disabled?: boolean
  search: string
  onSearchChange: (value: string) => void
  onSearchClear: () => void
  results: EntityOption[]
  isLoading: boolean
  resolvedNames: Record<string, string>
}) => {
  const selectedSet = new Set(selectedIds)

  const toggle = (id: string) => {
    if (selectedSet.has(id)) {
      onChange(selectedIds.filter((x) => x !== id))
    } else {
      onChange([...selectedIds, id])
    }
  }

  const chips = selectedIds.map((id) => ({
    id,
    name: resolvedNames[id] ?? '',
  }))

  return (
    <div
      className={cn('flex flex-col gap-2', {
        'opacity-60 pointer-events-none': disabled,
      })}
    >
      <SearchInput
        value={search}
        onChange={onSearchChange}
        onClear={onSearchClear}
        placeholder={`Search ${TARGET_KIND_LABELS_PLURAL[kind]}…`}
        labelClassName="w-full"
        className="w-full"
      />

      {chips.length > 0 ? (
        <div className="flex flex-wrap gap-1">
          {chips.map((c) => (
            <Badge
              key={c.id}
              theme="info"
              className="flex items-center gap-1"
            >
              <span>{entityPickerLabel(c.id, c.name)}</span>
              <button
                type="button"
                aria-label={`Remove ${c.name || c.id}`}
                onClick={() => toggle(c.id)}
                className="hover:opacity-80"
              >
                <Icon variant="XIcon" size="12" />
              </button>
            </Badge>
          ))}
        </div>
      ) : null}

      <div className="border border-neutral-200 dark:border-neutral-700 rounded-md max-h-56 overflow-y-auto">
        {isLoading ? (
          <div className="p-3">
            <Text variant="subtext" theme="neutral">Loading…</Text>
          </div>
        ) : results.length === 0 ? (
          <div className="p-3">
            <Text variant="subtext" theme="neutral">
              {search.trim()
                ? `No ${TARGET_KIND_LABELS_PLURAL[kind]} match "${search.trim()}".`
                : needsApp
                  ? `No ${TARGET_KIND_LABELS_PLURAL[kind]} in this app.`
                  : `No ${TARGET_KIND_LABELS_PLURAL[kind]} in this org.`}
            </Text>
          </div>
        ) : (
          <ul role="listbox" aria-multiselectable="true">
            {results.map((r) => {
              const checked = selectedSet.has(r.id)
              return (
                <li key={r.id}>
                  <button
                    type="button"
                    role="option"
                    aria-selected={checked}
                    onClick={() => toggle(r.id)}
                    className={cn(
                      'flex items-center justify-between w-full text-left px-3 py-2 hover:bg-black/5 dark:hover:bg-white/5',
                      { 'bg-primary-50 dark:bg-primary-900/30': checked }
                    )}
                  >
                    <span className="truncate">
                      <Text variant="base" weight="strong">
                        {r.name || r.id}
                      </Text>
                    </span>
                    {checked ? <Icon variant="CheckIcon" size="16" /> : null}
                  </button>
                </li>
              )
            })}
          </ul>
        )}
      </div>

      {results.length === PAGE_LIMIT ? (
        <Text variant="subtext" theme="neutral">
          Showing first {PAGE_LIMIT} results — refine your search to see more.
        </Text>
      ) : null}
    </div>
  )
}

const entityPickerLabel = (id: string, name: string): string => {
  if (!name) return id
  return `${name} (${id})`
}

export { entityPickerLabel }
