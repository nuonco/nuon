import { useQuery } from '@tanstack/react-query'
import { Button } from '@/components/common/Button'
import { Divider } from '@/components/common/Divider'
import { EmptyState } from '@/components/common/EmptyState'
import { ID } from '@/components/common/ID'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { Loading } from '@/components/common/Loading'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import { useInstall } from '@/hooks/use-install'
import { useInstallLink } from '@/hooks/use-install-path'
import { useOrg } from '@/hooks/use-org'
import { getInstallInputs } from '@/lib'
import type { TAPIError, TInstallInputs } from '@/types'
import { diffInputValues } from './input-diff'
import {
  ReconcileInputsDetails,
  ReconcileInputsDiff,
} from './ReconcileInputsDetails'

export interface IReconcileInputsPanel extends IPanel {
  /** Inputs the reconcile will run with — the run's pinned set while active. */
  inputsId?: string
  /** Inputs currently saved on the install. */
  currentInputsId?: string
  runActive?: boolean
  revisionId?: string
}

const PAGE_SIZE = 100
const MAX_PAGES = 20

// Records are newest first. A revision's diff also needs the record after it.
const loadInputs = async (
  orgId: string,
  installId: string,
  wanted: string[],
  needsPrevious?: string
) => {
  const records: TInstallInputs[] = []
  for (let page = 0; page < MAX_PAGES; page++) {
    const { data, pagination } = await getInstallInputs({
      orgId,
      installId,
      limit: PAGE_SIZE,
      offset: page * PAGE_SIZE,
    })
    records.push(...(data ?? []))
    const ids = records.map((record) => record.id)
    const found = wanted.every((id) => ids.includes(id))
    const previousLoaded =
      !needsPrevious || ids.indexOf(needsPrevious) < ids.length - 1
    if ((found && previousLoaded) || !pagination.hasNext) break
  }
  return records
}

export const useReconcileInputs = ({
  inputsId,
  currentInputsId,
  revisionId,
  isVisible,
}: IReconcileInputsPanel) => {
  const { org } = useOrg()
  const { install } = useInstall()
  const wanted = [revisionId, inputsId, currentInputsId].filter(
    (id): id is string => !!id
  )

  const { data, error, isLoading, refetch } = useQuery<
    TInstallInputs[],
    TAPIError
  >({
    queryKey: [
      'install-inputs-list',
      org?.id,
      install?.id,
      { revisionId, inputsId, currentInputsId },
    ],
    queryFn: () => loadInputs(org!.id, install!.id, wanted, revisionId),
    enabled: !!isVisible && !!org?.id && !!install?.id,
  })

  const index = revisionId
    ? (data?.findIndex((record) => record.id === revisionId) ?? -1)
    : -1
  const revision = index >= 0 ? data?.[index] : undefined
  const previous = revision ? data?.[index + 1] : undefined
  return { data, error, isLoading, refetch, revision, previous }
}

export const ReconcileInputsPanel = ({
  inputsId,
  currentInputsId,
  runActive,
  revisionId,
  ...props
}: IReconcileInputsPanel) => {
  const { org } = useOrg()
  const { install } = useInstall()
  const installLink = useInstallLink()
  const { data, error, isLoading, refetch, revision, previous } =
    useReconcileInputs({
      inputsId,
      currentInputsId,
      revisionId,
      isVisible: props.isVisible,
    })
  const pinned = data?.find((record) => record.id === inputsId)
  const current = data?.find((record) => record.id === currentInputsId)
  const savedSinceStart =
    !!runActive && !!inputsId && inputsId !== currentInputsId
  const shown = revisionId ? revision : runActive ? pinned : (pinned ?? current)
  const inputsHref = installLink({
    orgId: org?.id,
    installId: install?.id,
    appId: install?.app_id,
    suffix: '/configuration/inputs',
  })

  const body = () => {
    if (isLoading) return <Loading variant="large" />
    if (error && !data)
      return (
        <EmptyState
          variant="diagram"
          emptyTitle="Inputs failed to load"
          emptyMessage={
            error.description ||
            error.error ||
            'Unable to load inputs. This is usually temporary.'
          }
          action={<Button onClick={() => void refetch()}>Try again</Button>}
        />
      )
    if (!shown && (revisionId || (runActive && inputsId)))
      return (
        <EmptyState
          variant="diagram"
          emptyTitle="Revision not found"
          emptyMessage="This input revision is no longer available. View all inputs to check the history."
        />
      )
    return (
      <>
        {shown ? (
          <div className="grid grid-cols-2 gap-4">
            <LabeledValue label="Revision">
              <ID>{shown.id}</ID>
            </LabeledValue>
            <LabeledValue label="Saved">
              <Time time={shown.created_at} format="relative" />
            </LabeledValue>
          </div>
        ) : null}
        {revisionId && revision ? (
          <>
            <Divider dividerWord="Changes" />
            {previous ? (
              <ReconcileInputsDiff
                historical
                rows={diffInputValues(previous, revision)}
              />
            ) : (
              <Text variant="subtext" theme="neutral">
                No earlier revision is available for comparison.
              </Text>
            )}
          </>
        ) : savedSinceStart && pinned && current ? (
          <>
            <Divider dividerWord="Saved since start" />
            <Text variant="subtext" theme="neutral">
              This reconcile uses the inputs it started with. Inputs saved since
              apply to the next reconcile. Sensitive values are masked.
            </Text>
            <ReconcileInputsDiff rows={diffInputValues(pinned, current)} />
          </>
        ) : (
          <>
            <Divider dividerWord="Values" />
            <ReconcileInputsDetails pinned={shown} runActive={runActive} />
          </>
        )}
      </>
    )
  }

  return (
    <Panel
      {...props}
      heading={revisionId ? 'Input revision' : 'Reconcile inputs'}
      size="half"
      data-testid="reconcile-inputs-panel"
    >
      <div className="flex flex-col gap-6 shrink-0">
        {error && data ? (
          <Text variant="subtext" theme="neutral">
            Refresh failed. Showing the last loaded inputs.
          </Text>
        ) : null}
        {body()}
        <Link href={inputsHref}>View all inputs</Link>
      </div>
    </Panel>
  )
}
