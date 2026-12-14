import { useQuery } from '@tanstack/react-query'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Link } from '@/components/common/Link'
import { Loading } from '@/components/common/Loading'
import { Text } from '@/components/common/Text'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import { useInstall } from '@/hooks/use-install'
import { useInstallLink } from '@/hooks/use-install-path'
import { useOrg } from '@/hooks/use-org'
import { getInstallInputs } from '@/lib'
import type { TAPIError, TInstallInputs } from '@/types'
import { diffInputValues } from './input-diff'
import { ReconcileInputsDetails, ReconcileInputsDiff } from './ReconcileInputsDetails'

export interface IReconcileInputsPanel extends IPanel {
  /** Inputs the reconcile will run with — the run's pinned set while active. */
  inputsId?: string
  /** Inputs currently saved on the install. */
  currentInputsId?: string
  runActive?: boolean
}

export const ReconcileInputsPanel = ({
  inputsId,
  currentInputsId,
  runActive,
  ...props
}: IReconcileInputsPanel) => {
  const { org } = useOrg()
  const { install } = useInstall()
  const installLink = useInstallLink()

  const { data, error, isLoading, refetch } = useQuery<
    TInstallInputs[],
    TAPIError
  >({
    queryKey: ['install-inputs-list', org?.id, install?.id],
    queryFn: () => getInstallInputs({ orgId: org!.id, installId: install!.id }),
    enabled: !!props.isVisible && !!org?.id && !!install?.id,
  })

  const pinned = data?.find((record) => record.id === inputsId)
  const current = data?.find((record) => record.id === currentInputsId)
  const savedSinceStart =
    !!runActive && !!inputsId && inputsId !== currentInputsId
  const diffMode = savedSinceStart && !!pinned && !!current
  const diffRows = diffMode ? diffInputValues(pinned, current) : []
  const inputsHref = installLink({
    orgId: org?.id,
    installId: install?.id,
    appId: install?.app_id,
    suffix: '/configuration/inputs',
  })

  return (
    <Panel
      {...props}
      heading="Reconcile inputs"
      size="half"
      data-testid="reconcile-inputs-panel"
    >
      <div className="flex flex-col gap-6 shrink-0">
        {isLoading ? <Loading /> : null}
        {error && !data ? (
          <Banner theme="error">
            <div className="flex flex-wrap items-center justify-between gap-3 w-full">
              <Text variant="subtext">
                Unable to load inputs. {error.description || error.error}
              </Text>
              <Button size="sm" onClick={() => void refetch()}>
                Try again
              </Button>
            </div>
          </Banner>
        ) : null}
        {error && data ? (
          <Text variant="subtext" theme="neutral">
            Refreshing failed. Showing the last loaded inputs.
          </Text>
        ) : null}
        {!isLoading && !(error && !data) ? (
          diffMode ? (
            <>
              <Text variant="subtext" theme="neutral">
                This run is pinned to the inputs it started with. Values saved
                since are picked up by the next reconcile. Sensitive values are
                masked.
              </Text>
              <ReconcileInputsDiff rows={diffRows} />
            </>
          ) : (
            <ReconcileInputsDetails
              pinned={pinned ?? current}
              runActive={runActive}
            />
          )
        ) : null}
        <Link href={inputsHref}>View all inputs</Link>
      </div>
    </Panel>
  )
}
