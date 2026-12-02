import { Fragment } from 'react'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Link } from '@/components/common/Link'
import { Table } from '@/components/common/Table'
import { Text } from '@/components/common/Text'
import { Diff } from '@/components/diffs/Diff'
import type { TAPIError, TInstallResourceChanges } from '@/types'

export interface IDriftChangesDetails {
  data?: TInstallResourceChanges
  error?: TAPIError | null
  isLoading?: boolean
  isFetching?: boolean
  offset: number
  limit: number
  onPageChange: (offset: number) => void
  onRetry: () => void
  sourceDeployHref?: (change: TChange) => string | undefined
}

type TChange = NonNullable<TInstallResourceChanges['changes']>[number]

const changeValue = (change: TChange, side: 'old' | 'new') =>
  !change[`${side}_present`]
    ? 'Not present'
    : change.masked !== false
      ? '********'
      : JSON.stringify(change[side], null, 2)

export const DriftChangesDetails = ({
  data,
  error,
  isLoading = false,
  isFetching = false,
  offset,
  limit,
  onPageChange,
  onRetry,
  sourceDeployHref,
}: IDriftChangesDetails) => {
  const changes = data?.changes ?? []
  const total = data?.total ?? 0
  const unknown =
    !data?.refreshing &&
    (data?.inputs_state === 'unknown' || data?.outputs_state === 'unknown')

  return (
    <div
      className="flex flex-col gap-4 shrink-0"
      data-testid="drift-changes-details"
    >
      <Text variant="subtext" theme="neutral">
        Removed lines show previously applied or consumed values. Added lines
        show desired inputs or current upstream outputs. Sensitive values are
        masked.
      </Text>
      {data?.refreshing ? (
        <Banner theme="info" role="status">
          <Text variant="subtext">
            Refreshing changes. Recorded evidence is out of date. This panel
            updates automatically while open.
          </Text>
        </Banner>
      ) : null}
      {unknown ? (
        <Banner theme="neutral">
          <Text variant="subtext">
            {data?.inputs_state === 'unknown'
              ? 'Input history is unavailable. '
              : ''}
            {data?.outputs_state === 'unknown'
              ? 'Consumed output history is unavailable. '
              : ''}
            A future deployment will record these values for comparison.
          </Text>
        </Banner>
      ) : null}
      {error ? (
        <Banner theme="error" role="alert">
          <div className="flex flex-col items-start gap-2">
            <Text variant="subtext">
              Changes loading failed.{' '}
              {error.description || error.error || 'Try again to load changes.'}
            </Text>
            <Button onClick={onRetry} disabled={isFetching}>
              Retry
            </Button>
          </div>
        </Banner>
      ) : null}
      {!error || data
        ? (['input', 'output'] as const).map((kind) => {
            const entries = changes.filter((change) => change.kind === kind)
            if (
              !isLoading &&
              !entries.length &&
              data?.[`${kind}s_state`] !== 'changed'
            )
              return null
            const title = kind === 'input' ? 'Inputs' : 'Outputs'
            return (
              <section
                key={kind}
                aria-label={title}
                className="flex flex-col gap-3"
              >
                <Text level={3} variant="base" weight="strong">
                  {title}
                </Text>
                <Table<TChange>
                  tableId={`install-resource-${kind}-changes`}
                  className="[&>table]:min-w-0 [&>table]:table-fixed"
                  data={entries}
                  isLoading={isLoading}
                  skeletonRows={3}
                  enableSearch={false}
                  enableSorting={false}
                  emptyStateProps={{
                    emptyTitle: 'No changes on this page',
                    emptyMessage:
                      'Use pagination to review the remaining changes.',
                  }}
                  columns={[
                    {
                      accessorKey: 'name',
                      header: 'Name',
                      enableHiding: false,
                      meta: { card: 'title', className: 'w-2/5 align-top' },
                      cell: ({ row }) => (
                        <div className="flex min-w-0 flex-col items-start gap-2">
                          <Text
                            variant="subtext"
                            family="mono"
                            className="min-w-0 max-w-full break-words"
                          >
                            {row.original.name
                              ?.split('.')
                              .map((part, index) => (
                                <Fragment key={index}>
                                  {index ? '.' : null}
                                  <wbr />
                                  {part}
                                </Fragment>
                              ))}
                          </Text>
                          {sourceDeployHref?.(row.original) ? (
                            <Link href={sourceDeployHref(row.original)}>
                              View deploy
                            </Link>
                          ) : null}
                        </div>
                      ),
                    },
                    {
                      id: 'change',
                      header: 'Change',
                      meta: { className: 'w-3/5 align-top' },
                      cell: ({ row }) =>
                        row.original.masked !== false ? (
                          <div className="flex flex-col gap-1">
                            <Text variant="subtext" family="mono">
                              ********
                            </Text>
                            <Text variant="subtext" theme="neutral">
                              Sensitive value changed
                            </Text>
                            {!row.original.old_present ||
                            !row.original.new_present ? (
                              <Text variant="subtext" theme="neutral">
                                {!row.original.new_present
                                  ? 'Removed'
                                  : 'Added'}
                              </Text>
                            ) : null}
                          </div>
                        ) : (
                          <Diff
                            before={changeValue(row.original, 'old')}
                            after={changeValue(row.original, 'new')}
                            search={false}
                            lineNumbers={false}
                            defaultWrap
                            maxHeight={240}
                          />
                        ),
                    },
                  ]}
                />
              </section>
            )
          })
        : null}
      {!isLoading &&
      !error &&
      !changes.length &&
      !data?.refreshing &&
      !unknown &&
      total === 0 ? (
        <Text variant="subtext" theme="neutral">
          No input or output changes found.
        </Text>
      ) : null}
      {total > limit || offset > 0 ? (
        <nav
          aria-label="Changes pagination"
          className="flex flex-wrap items-center justify-between gap-3"
        >
          <Text variant="subtext" theme="neutral">
            {isLoading
              ? 'Loading changes'
              : data?.refreshing
                ? 'Refreshing changes'
                : changes.length
                  ? `${offset + 1}–${Math.min(offset + changes.length, total)} of ${total} changes`
                  : 'No changes on this page'}
          </Text>
          <div className="flex gap-2">
            <Button
              disabled={offset === 0 || isFetching}
              onClick={() => onPageChange(Math.max(0, offset - limit))}
            >
              Previous
            </Button>
            <Button
              disabled={offset + limit >= total || isFetching || !!error}
              onClick={() => onPageChange(offset + limit)}
            >
              Next
            </Button>
          </div>
        </nav>
      ) : null}
    </div>
  )
}
