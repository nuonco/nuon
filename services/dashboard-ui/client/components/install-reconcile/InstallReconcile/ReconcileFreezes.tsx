import { useState, type ReactNode } from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
import { DateTime } from 'luxon'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Dropdown } from '@/components/common/Dropdown'
import { EmptyState } from '@/components/common/EmptyState'
import { Expand } from '@/components/common/Expand'
import { Menu } from '@/components/common/Menu'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { useInstallPage } from '@/hooks/use-install-path'
import { useSurfaces } from '@/hooks/use-surfaces'
import { getReleasedFreezes } from '@/lib/ctl-api/installs/install-reconcile'
import type { TAPIError, TInstallReconcile, TSetFreezeBody } from '@/types'
import { FreezeAction, FreezeModal } from './FreezeAction'
import { HistoryFooter } from './HistoryFooter'

interface IFreezes {
  data?: TInstallReconcile
  error?: TAPIError | null
  onFreeze: (body: TSetFreezeBody) => Promise<void>
}

export const ReconcileFreezes = (props: IFreezes) => {
  const { org, install } = useInstallPage()
  const [released, setReleased] = useState(false)
  const history = useInfiniteQuery({
    queryKey: ['reconcile-history', org.id, install.id, 'freezes'],
    enabled: released,
    initialPageParam: '',
    queryFn: ({ pageParam }) =>
      getReleasedFreezes(org.id, install.id, pageParam),
    getNextPageParam: (page) => page.next,
    refetchInterval: 30000,
  })
  return (
    <FreezeList
      {...props}
      released={released}
      onFilter={setReleased}
      past={history.data?.pages.flatMap((p) => p.freezes ?? [])}
      footer={
        history.isLoading ? (
          <Text loading>Loading released freezes</Text>
        ) : (
          <HistoryFooter
            label="Load older freezes"
            isError={history.isError}
            hasNextPage={history.hasNextPage}
            isFetchingNextPage={history.isFetchingNextPage}
            onLoadMore={() => void history.fetchNextPage()}
            onRetry={() =>
              void (history.isFetchNextPageError
                ? history.fetchNextPage()
                : history.refetch())
            }
          />
        )
      }
    />
  )
}

const scopeLabel = (scope?: string) =>
  scope === 'both'
    ? 'Resource and dependents'
    : scope === 'dependents'
      ? 'Dependents only'
      : 'Resource only'

export const FreezeList = ({
  data,
  error,
  onFreeze,
  released,
  onFilter,
  past,
  footer,
}: IFreezes & {
  released: boolean
  onFilter: (released: boolean) => void
  past?: TInstallReconcile['freezes']
  footer?: ReactNode
}) => {
  const { addModal } = useSurfaces()
  const rows = released ? past : data ? (data.freezes ?? []) : undefined
  const resources = [
    ...(data?.stack ? [data.stack] : []),
    ...(data?.resources ?? []),
  ]
  const available = resources.filter(
    (r) => !data?.freezes?.some((h) => h.resource_id === r.id)
  )
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <Button
          size="sm"
          variant={released ? 'ghost' : 'secondary'}
          aria-pressed={!released}
          onClick={() => onFilter(false)}
        >
          Active ({data?.freezes?.length ?? 0})
        </Button>
        <Button
          size="sm"
          variant={released ? 'secondary' : 'ghost'}
          aria-pressed={released}
          onClick={() => onFilter(true)}
        >
          Released
        </Button>
        <div className="ml-auto">
          {data && !!available.length && (
            <Dropdown id="new-freeze" buttonText="New freeze" alignment="right">
              <Menu className="max-h-80 overflow-auto">
                <Text variant="label" theme="neutral">
                  Choose a resource
                </Text>
                {available.map((resource) => (
                  <Button
                    key={resource.id}
                    variant="ghost"
                    onClick={() =>
                      addModal(
                        <FreezeModal
                          resource={resource}
                          data={data}
                          onFreeze={onFreeze}
                        />,
                        'reconcile-freeze'
                      )
                    }
                  >
                    {resource.name}
                  </Button>
                ))}
              </Menu>
            </Dropdown>
          )}
        </div>
      </div>
      {data?.mode === 'off' && (
        <Banner theme="warn">
          Reconciliation is off. Saved freezes do not block deployments.
        </Banner>
      )}
      {!released && error && (
        <Banner theme="error">
          Unable to load active freezes. {error.description}
        </Banner>
      )}
      {rows === undefined && !error && !released && (
        <Text loading>Loading freezes</Text>
      )}
      {rows?.length === 0 && (
        <EmptyState
          variant="diagram"
          size="sm"
          emptyTitle={released ? 'No released freezes' : 'No active freezes'}
          emptyMessage={
            released
              ? 'Released freezes and their edits will appear here.'
              : 'Choose a resource to skip in future cycles.'
          }
        />
      )}
      {rows?.map((hold) => {
        const resource = resources.find((r) => r.id === hold.resource_id) ?? {
          id: hold.resource_id,
          name: hold.resource_name,
        }
        const name = released ? hold.resource_name : resource.name
        const affected =
          data?.resources?.filter((r) =>
            r.frozen_by?.includes(hold.resource_id!)
          ) ?? []
        const overlap = affected.filter((r) => (r.frozen_by?.length ?? 0) > 1)
        const overdue =
          hold.reminder && hold.reminder < DateTime.local().toISODate()!
        const releaseLabel = hold.expired
          ? 'Expired automatically'
          : `Released by ${hold.released_by_id}`
        return (
          <Expand
            key={hold.id}
            id={`freeze-${hold.id}`}
            interactiveHeading
            toggleLabel={`History for ${name}`}
            className="rounded-md border"
            headerClassName="p-4"
            heading={
              <div className="flex min-w-0 flex-1 flex-wrap items-center gap-3 pr-3">
                <div className="flex min-w-0 basis-full flex-col gap-1 break-words sm:flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <Text weight="strong">{name}</Text>
                    <Text variant="subtext" theme="neutral">
                      {scopeLabel(hold.scope)}
                      {!released && ` · ${affected.length} affected`}
                    </Text>
                  </div>
                  <Text>{hold.reason || 'No reason given.'}</Text>
                  <Text variant="subtext" theme="neutral">
                    {released
                      ? releaseLabel
                      : `Frozen by ${hold.created_by_id}`}{' '}
                    ·{' '}
                    <Time
                      time={released ? hold.released_at : hold.created_at}
                      format="relative"
                    />
                  </Text>
                </div>
                {!released && hold.expires_at && (
                  <Text variant="subtext">
                    Expires{' '}
                    <Time time={hold.expires_at} format="long-datetime" />
                  </Text>
                )}
                {!released && hold.reminder && (
                  <Text variant="subtext" theme={overdue ? 'warn' : 'neutral'}>
                    {overdue ? 'Reminder overdue' : 'Reminder'} ·{' '}
                    {DateTime.fromISO(hold.reminder).toLocaleString(
                      DateTime.DATE_MED
                    )}
                  </Text>
                )}
                {!released && data && (
                  <FreezeAction
                    data={data}
                    resource={resource}
                    onFreeze={onFreeze}
                  />
                )}
              </div>
            }
          >
            <div className="flex flex-col gap-3 border-t p-4 break-words">
              {!released && (
                <Text>
                  Affected: {affected.map((r) => r.name).join(', ') || 'None'}
                </Text>
              )}
              {!released && !!overlap.length && (
                <Text>
                  Still frozen if released:{' '}
                  {overlap.map((r) => r.name).join(', ')}
                </Text>
              )}
              <Text weight="strong">Freeze history</Text>
              {hold.revisions?.map((revision, i) => (
                <div key={i} className="flex flex-col gap-1">
                  <Text variant="subtext" theme="neutral">
                    {i === 0 ? 'Created' : 'Edited'} by {revision.actor_id} ·{' '}
                    <Time time={revision.at} />
                  </Text>
                  <Text>
                    {scopeLabel(revision.scope)} ·{' '}
                    {revision.reason || 'No reason given.'} ·{' '}
                    {revision.reminder
                      ? `Reminder: ${revision.reminder}`
                      : 'No reminder'}
                    {revision.expires_at ? (
                      <>
                        {' '}
                        · Expires{' '}
                        <Time
                          time={revision.expires_at}
                          format="long-datetime"
                        />
                      </>
                    ) : (
                      ' · No expiration'
                    )}
                  </Text>
                </div>
              ))}
              {hold.released_at && (
                <Text variant="subtext" theme="neutral">
                  {releaseLabel} · <Time time={hold.released_at} />
                </Text>
              )}
            </div>
          </Expand>
        )
      })}
      {released && footer}
    </div>
  )
}
