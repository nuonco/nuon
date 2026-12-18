import { Banner } from '@/components/common/Banner'
import { Icon } from '@/components/common/Icon'
import { LabelBadge } from '@/components/common/LabelBadge'
import { Text } from '@/components/common/Text'
import { ToggleButton } from '@/components/common/ToggleButton'
import { Input } from '@/components/common/form/Input'
import { FleetInstallContextTooltip } from '@/components/fleet/AppFleet/FleetInstallContextTooltip'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import type { TAppBranchInstallGroup, TAppFleetInstall } from '@/types'

export type TBulkMoveMode = 'existing' | 'create'

const selectorEntries = (group?: TAppBranchInstallGroup) =>
  Object.entries(group?.label_selector?.match_labels ?? {})

const SelectorLabels = ({ group }: { group?: TAppBranchInstallGroup }) => {
  const entries = selectorEntries(group)
  if (entries.length === 0) return null
  return (
    <div className="flex flex-wrap gap-1">
      {entries.map(([key, value]) => (
        <LabelBadge key={key} labelKey={key} labelValue={value} size="sm" />
      ))}
    </div>
  )
}

const concreteSelectorLabels = (group?: TAppBranchInstallGroup) =>
  selectorEntries(group).filter(([, value]) => value && value !== '*')

export interface IBulkMoveInstallGroupModal extends Omit<IModal, 'onSubmit'> {
  installs: TAppFleetInstall[]
  branchName?: string
  currentGroup?: string
  groups: TAppBranchInstallGroup[]
  mode: TBulkMoveMode
  targetGroup: string
  newGroupName: string
  newGroupNameError?: string
  isPending: boolean
  isLoading: boolean
  loadFailed: boolean
  onModeChange: (mode: TBulkMoveMode) => void
  onSelectGroup: (group: string) => void
  onNewGroupNameChange: (name: string) => void
  onConfirm: () => void
}

export const BulkMoveInstallGroupModal = ({
  installs,
  branchName,
  currentGroup,
  groups,
  mode,
  targetGroup,
  newGroupName,
  newGroupNameError,
  isPending,
  isLoading,
  loadFailed,
  onModeChange,
  onSelectGroup,
  onNewGroupNameChange,
  onConfirm,
  ...props
}: IBulkMoveInstallGroupModal) => {
  const count = installs.length
  const destinations = groups.filter(
    (group) => group.name && group.name !== currentGroup
  )
  const selected =
    mode === 'existing'
      ? groups.find((group) => group.name === targetGroup)
      : undefined
  const labelUpdates = concreteSelectorLabels(selected)
  const trimmedName = newGroupName.trim()
  const canMoveExisting = mode === 'existing' && !!targetGroup
  const canCreate =
    mode === 'create' &&
    !!trimmedName &&
    !groups.some((group) => group.name === trimmedName)
  const canSubmit =
    !isPending &&
    !isLoading &&
    !loadFailed &&
    (canMoveExisting || canCreate)

  const confirmLabel = isPending ? (
    <span className="flex items-center gap-2">
      <Icon variant="Loading" />
      {mode === 'create' ? 'Creating group' : 'Moving installs'}
    </span>
  ) : mode === 'create' ? (
    `Create group and move ${count} install${count === 1 ? '' : 's'}`
  ) : (
    `Move ${count} install${count === 1 ? '' : 's'}`
  )

  const disabledReason = (() => {
    if (isPending || isLoading || loadFailed) return undefined
    if (mode === 'existing' && !targetGroup) return 'Choose an install group'
    if (mode === 'create' && !trimmedName) return 'Enter a group name'
    if (mode === 'create' && groups.some((group) => group.name === trimmedName))
      return 'A group with this name already exists'
    return undefined
  })()

  return (
    <Modal
      size="lg"
      heading={
        <Text flex className="gap-3" variant="h3" weight="strong">
          <Icon variant="SwapIcon" size="24" />
          Move installs
        </Text>
      }
      primaryActionTrigger={{
        children: confirmLabel,
        disabled: !canSubmit,
        tooltipProps: disabledReason
          ? { tipContent: disabledReason }
          : undefined,
        onClick: onConfirm,
        variant: 'primary',
      }}
      secondaryActionTrigger={{
        children: 'Cancel',
        disabled: isPending,
        onClick: () => props.onClose?.(),
      }}
      {...props}
    >
      <div className="flex flex-col gap-6">
        <Banner theme="info">
          {mode === 'create' ? (
            <>
              Creates a pinned install group on{' '}
              {branchName ? <strong>{branchName}</strong> : 'this branch'} and
              moves the selected installs into it. Installs are reconciled
              immediately.
            </>
          ) : labelUpdates.length > 0 ? (
            <>
              Moving to <strong>{selected?.name}</strong> updates labels that
              group matches. Other labels stay, and installs are reconciled
              immediately.
            </>
          ) : (
            <>
              Pins the selected installs to one group on{' '}
              {branchName ? <strong>{branchName}</strong> : 'this branch'}.
              Labels stay unchanged, and installs are reconciled immediately.
            </>
          )}
        </Banner>

        <div className="flex flex-col gap-2">
          <Text variant="base" weight="strong">
            Selected installs
          </Text>
          <div className="flex flex-col gap-2 px-3 py-2.5 rounded-md bg-cool-grey-50 dark:bg-dark-grey-700">
            <Text variant="subtext" theme="neutral">
              {count} install{count === 1 ? '' : 's'}
              {currentGroup
                ? ` from ${currentGroup}`
                : ' with no install group'}
            </Text>
            <div className="flex flex-wrap gap-x-3 gap-y-1">
              {installs.slice(0, 8).map((install) => (
                <FleetInstallContextTooltip
                  key={install.id}
                  install={install}
                  position="bottom"
                >
                  <span className="inline-flex items-center gap-1 cursor-default">
                    <Text variant="body" family="mono">
                      {install.name ?? install.id}
                    </Text>
                    <Icon variant="InfoIcon" size={12} theme="neutral" />
                  </span>
                </FleetInstallContextTooltip>
              ))}
              {count > 8 ? (
                <Text variant="subtext" theme="neutral">
                  +{count - 8} more
                </Text>
              ) : null}
            </div>
          </div>
        </div>

        <div className="flex flex-col gap-2">
          <Text variant="base" weight="strong">
            Destination
          </Text>
          <ToggleButton<TBulkMoveMode>
            label="Destination mode"
            value={mode}
            onChange={onModeChange}
            options={[
              { value: 'existing', label: 'Existing group' },
              { value: 'create', label: 'New group' },
            ]}
          />
        </div>

        {isLoading && (
          <div className="flex items-center gap-2">
            <Icon variant="Loading" size={14} />
            <Text variant="subtext" theme="neutral">
              Loading install groups
            </Text>
          </div>
        )}

        {loadFailed && (
          <Banner theme="error">
            Install groups could not be loaded. Try again in a moment.
          </Banner>
        )}

        {!isLoading && !loadFailed && mode === 'existing' && (
          <>
            {destinations.length > 0 ? (
              <div className="flex flex-col gap-2">
                <Text variant="base" weight="strong">
                  Move to
                </Text>
                <div className="flex flex-col gap-2">
                  {destinations.map((group) => {
                    const isSelected = targetGroup === group.name
                    return (
                      <button
                        key={group.id ?? group.name}
                        type="button"
                        disabled={isPending}
                        onClick={() =>
                          group.name && onSelectGroup(group.name)
                        }
                        className={`flex items-center justify-between gap-3 px-3 py-2.5 rounded-md text-left w-full cursor-pointer focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary-500 ${
                          isSelected
                            ? 'bg-primary-50 dark:bg-primary-900/30 ring-1 ring-primary-500'
                            : 'bg-cool-grey-50 dark:bg-dark-grey-700 hover:bg-cool-grey-100 dark:hover:bg-dark-grey-600'
                        }`}
                      >
                        <div className="flex min-w-0 flex-col gap-1.5">
                          <div className="flex items-center gap-2">
                            <Text
                              variant="body"
                              weight="strong"
                              className="truncate"
                              family="mono"
                            >
                              {group.name}
                            </Text>
                            {group.default && (
                              <Text variant="subtext" theme="neutral">
                                Default group
                              </Text>
                            )}
                          </div>
                          <SelectorLabels group={group} />
                        </div>
                        {isSelected && (
                          <span className="flex shrink-0 items-center gap-1 text-xs text-primary-700 dark:text-primary-300">
                            <Icon variant="CheckIcon" size={14} />
                            Selected
                          </span>
                        )}
                      </button>
                    )
                  })}
                </div>
              </div>
            ) : (
              <Banner theme="warn">
                {groups.length === 0
                  ? 'This branch has no install groups. Create a group to move these installs.'
                  : 'This branch has no other install groups. Create a group instead.'}
              </Banner>
            )}
          </>
        )}

        {!isLoading && !loadFailed && mode === 'create' && (
          <div className="flex flex-col gap-2">
            <Text variant="base" weight="strong">
              Group name
            </Text>
            <Input
              id="bulk-move-new-group-name"
              aria-label="New install group name"
              value={newGroupName}
              onChange={(e) => onNewGroupNameChange(e.target.value)}
              placeholder="canary"
              disabled={isPending}
              error={!!newGroupNameError}
              errorMessage={newGroupNameError}
              className="!font-mono"
            />
            <Text variant="subtext" theme="neutral">
              Selected installs are pinned to this group. You can add label
              selectors later in the deployment plan.
            </Text>
          </div>
        )}

        {mode === 'existing' && labelUpdates.length > 0 && (
          <div className="flex flex-col gap-2">
            <Text variant="base" weight="strong">
              Label updates
            </Text>
            <div className="flex flex-wrap gap-1">
              {labelUpdates.map(([key, value]) => (
                <LabelBadge
                  key={key}
                  labelKey={key}
                  labelValue={value}
                  size="sm"
                />
              ))}
            </div>
            <Text variant="subtext" theme="neutral">
              Applied only where an install is missing or differs from these
              values.
            </Text>
          </div>
        )}
      </div>
    </Modal>
  )
}
