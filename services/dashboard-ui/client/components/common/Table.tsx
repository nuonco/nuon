import { useEffect, useMemo, useState, type ReactNode } from 'react'
import {
  useReactTable,
  getCoreRowModel,
  getFilteredRowModel,
  getSortedRowModel,
  flexRender,
  ColumnDef,
  SortingState,
  type FilterFn,
} from '@tanstack/react-table'
import { PaginationProvider } from '@/providers/pagination-provider'
import { usePagination } from '@/hooks/use-pagination'
import { useTableVersion } from '@/hooks/use-table-version'
import { cn } from '@/utils/classnames'
import { DebouncedSearchInput } from './DeboundedSearch'
import { EmptyState, type IEmptyState } from './EmptyState'
import { Icon } from './Icon'
import { Pagination, type IPagination } from './Pagination'
import { SearchInput } from './SearchInput'
import { Skeleton } from './Skeleton'
import {
  selectColumn,
  SelectionToolbar,
  useTableSelection,
  type TTableSelectionProps,
} from './table-selection'
import { TableV2 } from './TableV2'

const localSearchFilter: FilterFn<any> = (row, _columnId, filterValue) => {
  const query = String(filterValue ?? '')
    .trim()
    .toLowerCase()
  if (!query) return true
  return Object.values(row.original as Record<string, unknown>).some(
    (value) => {
      if (value == null) return false
      if (typeof value === 'object') {
        return JSON.stringify(value).toLowerCase().includes(query)
      }
      return String(value).toLowerCase().includes(query)
    }
  )
}

function SkeletonCell() {
  return <Skeleton height="24px" width="100%" />
}

const columnClassName = (column: { meta?: unknown }) =>
  (column.meta as { className?: string } | undefined)?.className

export interface ITable<TData extends object>
  extends TTableSelectionProps<TData> {
  className?: string
  columns: ColumnDef<TData, any>[]
  data: TData[]
  emptyMessage?: string
  emptyStateProps?: IEmptyState
  enableSorting?: boolean
  enableSearch?: boolean
  filterActions?: ReactNode
  initialSorting?: SortingState
  isLoading?: boolean
  pagination?: Omit<IPagination, 'position'>
  searchMode?: 'url' | 'local'
  searchPlaceholder?: string
  skeletonRows?: number
  tableId?: string
}

export function TableBase<TData extends object>({
  className = '',
  columns,
  data,
  emptyMessage = 'No data found',
  emptyStateProps = { emptyMessage: 'No data found' },
  enableSorting = true,
  enableSearch = true,
  filterActions,
  initialSorting = [],
  isLoading = false,
  pagination,
  searchMode = 'url',
  searchPlaceholder,
  skeletonRows = 5,
  selectable = false,
  getRowId,
  selectedIds,
  onSelectedIdsChange,
  selectionActions,
}: ITable<TData>) {
  const { isPaginating, setIsPaginating } = usePagination()
  const [sorting, setSorting] = useState<SortingState>(initialSorting)
  const [localSearch, setLocalSearch] = useState('')
  const selection = useTableSelection({
    data,
    selectable,
    getRowId,
    selectedIds,
    onSelectedIdsChange,
  })
  const useLocalSearch = enableSearch && searchMode === 'local'

  const resolvedColumns = useMemo(() => {
    if (!selectable || !getRowId) return columns
    return [
      selectColumn<TData>({
        selectedIds: selection.selectedIds,
        allSelected: selection.allSelected,
        someSelected: selection.someSelected,
        getRowId,
        onToggle: selection.toggle,
        onToggleAll: selection.toggleAll,
      }),
      ...columns,
    ]
  }, [
    columns,
    selectable,
    getRowId,
    selection.selectedIds,
    selection.allSelected,
    selection.someSelected,
    selection.toggle,
    selection.toggleAll,
  ])

  const table = useReactTable({
    data,
    columns: resolvedColumns,
    state: {
      sorting,
      globalFilter: useLocalSearch ? localSearch : undefined,
    },
    onSortingChange: enableSorting ? setSorting : undefined,
    onGlobalFilterChange: useLocalSearch ? setLocalSearch : undefined,
    getCoreRowModel: getCoreRowModel(),
    getFilteredRowModel: useLocalSearch ? getFilteredRowModel() : undefined,
    getSortedRowModel: enableSorting ? getSortedRowModel() : undefined,
    globalFilterFn: useLocalSearch ? localSearchFilter : undefined,
    getRowId: getRowId ? (row) => getRowId(row) : undefined,
  })

  useEffect(() => {
    setIsPaginating(false)
  }, [data])

  const renderSkeletonRows = () =>
    Array.from({ length: pagination?.limit || skeletonRows }).map((_, i) => (
      <tr key={`skeleton-row-${i}`}>
        {resolvedColumns.map((column, j) => (
          <td
            key={`skeleton-cell-${j}`}
            className={cn('py-3 px-4 border-t', columnClassName(column))}
          >
            <SkeletonCell />
          </td>
        ))}
      </tr>
    ))

  const hasSelectionChrome = selectable && selection.selectionCount > 0
  const hasLeftChrome = enableSearch || hasSelectionChrome
  const showToolbar = hasLeftChrome || filterActions

  return (
    <div className="flex flex-col gap-3 w-full">
      {showToolbar ? (
        <div className="flex flex-row flex-wrap items-center justify-between gap-3">
          {hasLeftChrome ? (
            <div className="flex flex-wrap items-center gap-3">
              {enableSearch ? (
                useLocalSearch ? (
                  <SearchInput
                    labelClassName="w-full md:w-fit"
                    className="w-full md:w-fit"
                    placeholder={searchPlaceholder}
                    value={localSearch}
                    onChange={setLocalSearch}
                  />
                ) : (
                  <DebouncedSearchInput
                    labelClassName="w-full md:w-fit"
                    className="w-full md:w-fit"
                    placeholder={searchPlaceholder}
                  />
                )
              ) : null}
              {hasSelectionChrome ? (
                <SelectionToolbar
                  selectionCount={selection.selectionCount}
                  selectedIds={selection.selectedIds}
                  selectedRows={selection.selectedRows}
                  clearSelection={selection.clearSelection}
                  selectionActions={selectionActions}
                />
              ) : null}
            </div>
          ) : null}
          {filterActions ? (
            <div
              className={`flex flex-wrap gap-3 ${!hasLeftChrome ? 'w-full justify-end' : 'w-full md:w-fit'}`}
            >
              {filterActions}
            </div>
          ) : null}
        </div>
      ) : null}
      <div className={`overflow-x-auto rounded-lg border ${className}`}>
        <table className="w-full min-w-[800px] text-sm">
          <thead className="rounded-lg">
            {table.getHeaderGroups().map((headerGroup) => (
              <tr key={headerGroup.id}>
                {headerGroup.headers.map((header, idx) => (
                  <th
                    key={header.id}
                    className={cn(
                      'py-3 px-4 text-left bg-cool-grey-100 dark:bg-dark-grey-700',
                      columnClassName(header.column.columnDef),
                      {
                        'cursor-pointer select-none':
                          header.column.getCanSort(),
                        'rounded-tl-lg': idx === 0,
                        'rounded-tr-lg': idx === headerGroup.headers.length - 1,
                      }
                    )}
                    onClick={
                      header.column.getCanSort()
                        ? header.column.getToggleSortingHandler()
                        : undefined
                    }
                  >
                    <span className="flex gap-1 items-center">
                      <span className="font-normal font-sans">
                        {flexRender(
                          header.column.columnDef.header,
                          header.getContext()
                        )}
                      </span>
                      {header.column.getCanSort() && (
                        <span>
                          {header.column.getIsSorted() === 'asc' ? (
                            <Icon variant="SortDescendingIcon" />
                          ) : header.column.getIsSorted() === 'desc' ? (
                            <Icon variant="SortAscendingIcon" />
                          ) : (
                            ''
                          )}
                        </span>
                      )}
                    </span>
                  </th>
                ))}
              </tr>
            ))}
          </thead>
          <tbody>
            {isLoading || isPaginating ? (
              renderSkeletonRows()
            ) : table.getRowModel().rows.length === 0 ? (
              <tr>
                <td
                  colSpan={resolvedColumns.length}
                  className="text-center py-8"
                >
                  <EmptyState variant="table" {...emptyStateProps} />
                </td>
              </tr>
            ) : (
              table.getRowModel().rows.map((row) => (
                <tr key={row.id}>
                  {row.getVisibleCells().map((cell) => (
                    <td
                      key={cell.id}
                      className={cn(
                        'py-3 px-4 border-t',
                        columnClassName(cell.column.columnDef)
                      )}
                    >
                      {flexRender(
                        cell.column.columnDef.cell,
                        cell.getContext()
                      )}
                    </td>
                  ))}
                </tr>
              ))
            )}
          </tbody>
        </table>
        {pagination && (pagination.hasNext || pagination.offset !== 0) ? (
          <div className="flex items-center justify-center w-full border-t py-2">
            <Pagination {...pagination} />
          </div>
        ) : null}
      </div>
    </div>
  )
}

export const Table = <T extends object>({
  tableId,
  emptyMessage,
  emptyStateProps,
  skeletonRows,
  ...props
}: ITable<T>) => {
  const tableVersion = useTableVersion()

  if (tableVersion === 'v2' && tableId) {
    return (
      <TableV2<T>
        {...props}
        tableId={tableId}
        loadingRows={skeletonRows}
        emptyStateProps={
          emptyStateProps ?? (emptyMessage ? { emptyMessage } : undefined)
        }
      />
    )
  }

  return (
    <PaginationProvider>
      <TableBase<T>
        {...props}
        columns={props.columns.filter((column) => !column.meta?.defaultHidden)}
        emptyMessage={emptyMessage}
        emptyStateProps={emptyStateProps}
        skeletonRows={skeletonRows}
      />
    </PaginationProvider>
  )
}
