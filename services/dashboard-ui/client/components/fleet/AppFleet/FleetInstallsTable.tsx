import type { ColumnDef } from '@tanstack/react-table'
import { Badge } from '@/components/common/Badge'
import { ID } from '@/components/common/ID'
import { Icon } from '@/components/common/Icon'
import { LabelBadge } from '@/components/common/LabelBadge'
import { Link } from '@/components/common/Link'
import { Status } from '@/components/common/Status'
import { Table } from '@/components/common/Table'
import { Text } from '@/components/common/Text'
import type { TTableSelectionProps } from '@/components/common/table-selection'
import { useInstallHref } from '@/hooks/use-install-path'
import type { TAppFleetInstall } from '@/types'
import { FleetInstallContextTooltip } from './FleetInstallContextTooltip'
import { NO_SIGNAL, ROLLOUT_OPTIONS } from './fleet-utils'

const Missing = () => <Icon variant="MinusIcon" />

export const RolloutBadge = ({ rollout }: { rollout?: string }) => {
  if (rollout !== 'applied' && rollout !== 'behind') return <Missing />
  return (
    <Badge size="sm" theme={rollout === 'applied' ? 'success' : 'warn'}>
      {ROLLOUT_OPTIONS.find((option) => option.value === rollout)?.label}
    </Badge>
  )
}

const InstallName = ({
  install,
  orgId,
  appId,
  labelColors,
}: {
  install: TAppFleetInstall
  orgId?: string
  appId?: string
  labelColors?: Record<string, string>
}) => {
  const installHref = useInstallHref()
  return (
    <span>
      <Text variant="body" className="inline-flex items-center gap-1.5">
        <Link
          href={installHref({ orgId, appId, installId: install.id })}
          variant="inline"
        >
          {install.name}
        </Link>
        <FleetInstallContextTooltip
          install={install}
          labelColors={labelColors}
        >
          <span className="inline-flex cursor-default">
            <Icon variant="InfoIcon" size={12} theme="neutral" />
          </span>
        </FleetInstallContextTooltip>
      </Text>
      <ID>{install.id}</ID>
    </span>
  )
}

const buildColumns = ({
  orgId,
  appId,
  labelColors,
  showLabels,
}: {
  orgId?: string
  appId?: string
  labelColors?: Record<string, string>
  showLabels: boolean
}): ColumnDef<TAppFleetInstall>[] => [
  {
    accessorKey: 'name',
    header: 'Install name',
    enableHiding: false,
    meta: { className: 'w-1/4', card: 'title' },
    cell: (info) => (
      <InstallName
        install={info.row.original}
        orgId={orgId}
        appId={appId}
        labelColors={labelColors}
      />
    ),
  },
  {
    id: 'rollout',
    header: 'Desired config',
    enableSorting: false,
    meta: { className: 'w-36' },
    cell: (info) => <RolloutBadge rollout={info.row.original.rollout} />,
  },
  {
    id: 'health',
    header: 'Health',
    enableSorting: false,
    meta: { card: 'status' },
    cell: (info) => {
      const health = info.row.original.health
      return !health || health === NO_SIGNAL ? (
        <Missing />
      ) : (
        <Status status={health} />
      )
    },
  },
  {
    id: 'runner',
    header: 'Runner',
    enableSorting: false,
    cell: (info) => (
      <Status status={info.row.original.runner_status || 'unknown'} />
    ),
  },
  ...(showLabels
    ? [
        {
          id: 'labels',
          header: 'Labels',
          enableSorting: false,
          cell: (info) => {
            const labels = info.row.original.labels ?? {}
            const keys = Object.keys(labels).sort()
            if (!keys.length) return <Missing />
            return (
              <span className="flex flex-wrap gap-1">
                {keys.map((key) => (
                  <LabelBadge
                    key={key}
                    size="sm"
                    labelKey={key}
                    labelValue={labels[key]}
                    customColor={labelColors?.[key]}
                  />
                ))}
              </span>
            )
          },
        } satisfies ColumnDef<TAppFleetInstall>,
      ]
    : []),
]

export interface IFleetInstallsTable
  extends TTableSelectionProps<TAppFleetInstall> {
  installs: TAppFleetInstall[]
  orgId?: string
  appId?: string
  labelColors?: Record<string, string>
  showLabels?: boolean
  isLoading?: boolean
}

export const FleetInstallsTable = ({
  installs,
  orgId,
  appId,
  labelColors,
  showLabels = true,
  isLoading,
  selectable,
  getRowId,
  selectedIds,
  onSelectedIdsChange,
  selectionActions,
}: IFleetInstallsTable) => (
  <Table<TAppFleetInstall>
    tableId={showLabels ? 'fleet-installs' : 'fleet-group-installs'}
    columns={buildColumns({ orgId, appId, labelColors, showLabels })}
    data={installs}
    enableSearch
    searchMode="local"
    searchPlaceholder="Search installs..."
    enableSorting={false}
    isLoading={isLoading}
    selectable={selectable}
    getRowId={getRowId}
    selectedIds={selectedIds}
    onSelectedIdsChange={onSelectedIdsChange}
    selectionActions={selectionActions}
  />
)
