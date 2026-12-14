import { EmptyState } from '@/components/common/EmptyState'
import { PropertyGrid } from '@/components/common/PropertyGrid'
import { Text } from '@/components/common/Text'
import { InputValue } from '@/components/installs/management/InputValue'
import type { TInstallInputs } from '@/types'
import { diffInputValues, displayInputValue } from './input-diff'

export interface IReconcileInputsDetails {
  pinned?: TInstallInputs
  runActive?: boolean
}

// Values view: the inputs the reconcile will run with, or is pinned to while a
// run is active. Loading and error states live in the panel shell so they also
// cover the diff view.
export const ReconcileInputsDetails = ({
  pinned,
  runActive,
}: IReconcileInputsDetails) => {
  const valueRows = pinned
    ? Object.keys({ ...pinned.redacted_values, ...pinned.values })
        .sort()
        .map((key) => ({ key, value: displayInputValue(pinned, key) }))
    : []

  return (
    <>
      <Text variant="subtext" theme="neutral">
        {runActive
          ? 'This run is pinned to these inputs. Values saved after it started are picked up by the next reconcile.'
          : 'Reconcile runs with these inputs. Saved changes apply to the next reconcile.'}
      </Text>
      {valueRows.length ? (
        <PropertyGrid
          gridTemplate="minmax(0, 1fr) minmax(0, 2fr)"
          columns={[
            { key: 'key', header: 'Input' },
            { key: 'value', header: 'Value' },
          ]}
          values={valueRows.map((row) => ({
            key: (
              <Text
                variant="subtext"
                family="mono"
                weight="strong"
                nowrap
                className="truncate"
                title={row.key}
              >
                {row.key}
              </Text>
            ),
            value: <InputValue value={row.value} />,
          }))}
        />
      ) : (
        <EmptyState
          emptyTitle="No inputs configured"
          emptyMessage="This install doesn't have any inputs yet."
          variant="diagram"
          size="sm"
        />
      )}
    </>
  )
}

export interface IReconcileInputsDiff {
  rows: ReturnType<typeof diffInputValues>
}

export const ReconcileInputsDiff = ({ rows }: IReconcileInputsDiff) => {
  if (!rows.length) {
    return (
      <Text variant="subtext" theme="neutral">
        No differences between the pinned and saved inputs.
      </Text>
    )
  }
  return (
    <PropertyGrid
      gridTemplate="minmax(0, 1fr) minmax(0, 1.5fr) minmax(0, 1.5fr)"
      columns={[
        { key: 'key', header: 'Input' },
        { key: 'pinned', header: 'Pinned' },
        { key: 'current', header: 'Current' },
      ]}
      values={rows.map((row) => ({
        key: (
          <Text
            variant="subtext"
            family="mono"
            weight="strong"
            nowrap
            className="truncate"
            title={row.key}
          >
            {row.key}
          </Text>
        ),
        pinned: <InputValue value={row.pinned} />,
        current: <InputValue value={row.current} />,
      }))}
    />
  )
}
