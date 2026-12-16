import { ClickToCopy } from '@/components/common/ClickToCopy'
import { EmptyState } from '@/components/common/EmptyState'
import { KeyValueList } from '@/components/common/KeyValueList'
import { LabeledValue } from '@/components/common/LabeledValue'
import { PropertyGrid } from '@/components/common/PropertyGrid'
import { Text } from '@/components/common/Text'
import { InputValue } from '@/components/installs/management/InputValue'
import type { TInstallInputs } from '@/types'
import {
  getComponentOverrideKind,
  getInputDisplayName,
} from '@/utils/install-utils'
import { diffInputValues, displayInputValue } from './input-diff'

export interface IReconcileInputsDetails {
  pinned?: TInstallInputs
  runActive?: boolean
}

const StructuredValue = ({ name, value }: { name: string; value?: string }) =>
  value === undefined ? (
    <Text variant="subtext" theme="neutral">
      Not set
    </Text>
  ) : (
    <InputValue name={name} value={value} />
  )

export const ReconcileInputsDetails = ({
  pinned,
  runActive,
}: IReconcileInputsDetails) => {
  const keys = pinned
    ? Object.keys({ ...pinned.redacted_values, ...pinned.values }).sort()
    : []
  const scalars = keys.filter((key) => !getComponentOverrideKind(key))
  const structured = keys.filter((key) => getComponentOverrideKind(key))

  return (
    <>
      <Text variant="subtext" theme="neutral">
        {runActive
          ? 'This reconcile uses these inputs. Inputs saved after it started apply to the next reconcile.'
          : 'The next reconcile uses these inputs.'}
      </Text>
      {keys.length ? (
        <div className="flex flex-col gap-6">
          {scalars.length ? (
            <KeyValueList
              values={scalars.map((key) => ({
                key: getInputDisplayName(key),
                value: displayInputValue(pinned, key) ?? '',
                type: 'string',
              }))}
            />
          ) : null}
          {structured.map((key) => (
            <LabeledValue key={key} label={getInputDisplayName(key)}>
              <StructuredValue
                name={key}
                value={displayInputValue(pinned, key)}
              />
            </LabeledValue>
          ))}
        </div>
      ) : (
        <EmptyState
          emptyTitle="No inputs configured"
          emptyMessage="Inputs saved on this install will appear here and apply to the next reconcile."
          variant="diagram"
          size="sm"
        />
      )}
    </>
  )
}

export interface IReconcileInputsDiff {
  rows: ReturnType<typeof diffInputValues>
  historical?: boolean
}

const OldValue = ({ value }: { value?: string }) => (
  <ClickToCopy>
    <Text
      className="line-through"
      variant="subtext"
      theme="error"
      family="mono"
    >
      {value ?? '(empty)'}
    </Text>
  </ClickToCopy>
)

const NewValue = ({ value }: { value?: string }) => (
  <ClickToCopy className="self-start">
    <Text variant="subtext" theme="success" family="mono">
      {value ?? '(empty)'}
    </Text>
  </ClickToCopy>
)

export const ReconcileInputsDiff = ({
  rows,
  historical,
}: IReconcileInputsDiff) => {
  if (!rows.length) {
    return (
      <Text variant="subtext" theme="neutral">
        {historical
          ? 'No visible differences between these revisions.'
          : 'No visible differences between the pinned and saved inputs.'}
      </Text>
    )
  }
  const before = historical ? 'Previous value' : 'Pinned value'
  const after = historical ? 'New value' : 'Saved value'
  const scalars = rows.filter((row) => !getComponentOverrideKind(row.key))
  const structured = rows.filter((row) => getComponentOverrideKind(row.key))
  return (
    <div className="flex flex-col gap-4">
      {scalars.length ? (
        <PropertyGrid
          gridTemplate="auto 1fr 1fr"
          columns={[
            { key: 'name', header: 'Input' },
            { key: 'pinned', header: before },
            { key: 'current', header: after },
          ]}
          values={scalars.map((row) => ({
            name: (
              <Text variant="subtext" family="mono" className="break-all">
                {getInputDisplayName(row.key)}
              </Text>
            ),
            pinned: <OldValue value={row.pinned} />,
            current: <NewValue value={row.current} />,
          }))}
        />
      ) : null}
      {structured.map((row) => (
        <div key={row.key} className="flex flex-col gap-3">
          <Text variant="subtext" weight="strong" family="mono">
            {getInputDisplayName(row.key)}
          </Text>
          <LabeledValue label={before} className="min-w-0">
            <StructuredValue name={row.key} value={row.pinned} />
          </LabeledValue>
          <LabeledValue label={after} className="min-w-0">
            <StructuredValue name={row.key} value={row.current} />
          </LabeledValue>
        </div>
      ))}
    </div>
  )
}
