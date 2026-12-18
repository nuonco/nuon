import { useEffect, useRef, useState, type ReactNode } from 'react'
import type { ColumnDef } from '@tanstack/react-table'
import { Button } from '@/components/common/Button'
import { Text } from '@/components/common/Text'
import { Checkbox } from '@/components/common/form/CheckboxInput'

export type TTableSelectionContext<TData extends object> = {
  selectedIds: Set<string>
  selectedRows: TData[]
  clearSelection: () => void
}

export type TTableSelectionActions<TData extends object> =
  | ReactNode
  | ((ctx: TTableSelectionContext<TData>) => ReactNode)

export type TTableSelectionProps<TData extends object> = {
  selectable?: boolean
  getRowId?: (row: TData) => string
  selectedIds?: Set<string>
  onSelectedIdsChange?: (ids: Set<string>) => void
  selectionActions?: TTableSelectionActions<TData>
}

export const useTableSelection = <TData extends object>({
  data,
  selectable = false,
  getRowId,
  selectedIds: controlledIds,
  onSelectedIdsChange,
}: {
  data: TData[]
  selectable?: boolean
  getRowId?: (row: TData) => string
  selectedIds?: Set<string>
  onSelectedIdsChange?: (ids: Set<string>) => void
}) => {
  const [uncontrolledIds, setUncontrolledIds] = useState<Set<string>>(
    () => new Set()
  )
  const isControlled = controlledIds !== undefined
  const selectedIds = isControlled ? controlledIds : uncontrolledIds
  const selectedIdsRef = useRef(selectedIds)
  selectedIdsRef.current = selectedIds

  const rowIds =
    selectable && getRowId ? data.map(getRowId).filter(Boolean) : []
  const rowIdKey = rowIds.join('|')

  const commit = (next: Set<string>) => {
    if (!isControlled) setUncontrolledIds(next)
    onSelectedIdsChange?.(next)
  }

  useEffect(() => {
    if (!selectable) return
    const visible = new Set(rowIds)
    const current = selectedIdsRef.current
    const next = new Set([...current].filter((id) => visible.has(id)))
    if (next.size === current.size) return
    commit(next)
  }, [selectable, rowIdKey])

  const clearSelection = () => commit(new Set())

  const toggle = (id: string) => {
    const next = new Set(selectedIds)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    commit(next)
  }

  const toggleAll = (selectAll: boolean) => {
    if (!selectAll) {
      clearSelection()
      return
    }
    commit(new Set(rowIds))
  }

  const selectedRows =
    selectable && getRowId
      ? data.filter((row) => selectedIds.has(getRowId(row)))
      : []

  const allSelected =
    rowIds.length > 0 && rowIds.every((id) => selectedIds.has(id))
  const someSelected = selectedIds.size > 0 && !allSelected

  return {
    selectedIds,
    selectedRows,
    clearSelection,
    toggle,
    toggleAll,
    allSelected,
    someSelected,
    selectionCount: selectedIds.size,
  }
}

export const selectColumn = <TData extends object>({
  selectedIds,
  allSelected,
  someSelected,
  getRowId,
  onToggle,
  onToggleAll,
}: {
  selectedIds: Set<string>
  allSelected: boolean
  someSelected: boolean
  getRowId: (row: TData) => string
  onToggle: (id: string) => void
  onToggleAll: (selectAll: boolean) => void
}): ColumnDef<TData> => ({
  id: 'select',
  enableSorting: false,
  enableHiding: false,
  meta: { className: 'w-10', card: 'select' },
  header: () => (
    <Checkbox
      aria-label="Select all rows"
      checked={allSelected}
      indeterminate={someSelected}
      onChange={() => onToggleAll(!allSelected)}
    />
  ),
  cell: ({ row }) => {
    const id = getRowId(row.original)
    if (!id) return null
    return (
      <Checkbox
        aria-label={`Select row ${id}`}
        checked={selectedIds.has(id)}
        onChange={() => onToggle(id)}
      />
    )
  },
})

export const SelectionToolbar = <TData extends object>({
  selectionCount,
  selectedIds,
  selectedRows,
  clearSelection,
  selectionActions,
}: {
  selectionCount: number
  selectedIds: Set<string>
  selectedRows: TData[]
  clearSelection: () => void
  selectionActions?: TTableSelectionActions<TData>
}) => {
  if (selectionCount === 0) return null

  const actions =
    typeof selectionActions === 'function'
      ? selectionActions({ selectedIds, selectedRows, clearSelection })
      : selectionActions

  return (
    <div className="flex flex-wrap items-center gap-3">
      <div className="flex items-center gap-2">
        <Button variant="secondary" onClick={clearSelection}>
          Deselect
        </Button>
        {actions}
      </div>
      <Text variant="subtext" theme="neutral" aria-live="polite">
        {selectionCount} selected
      </Text>
    </div>
  )
}
