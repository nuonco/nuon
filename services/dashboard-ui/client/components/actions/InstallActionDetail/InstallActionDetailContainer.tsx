import { useParams } from 'react-router'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Icon } from '@/components/common/Icon'
import { InstallActionManualRunButton } from '@/components/actions/InstallActionManualRun'
import { AdminDashboardLink } from '@/components/admin/AdminDashboardLink'
import { InstallActionRunTimeline } from '@/components/actions/InstallActionRunTimeline'
import { InstallCronOfflineBanner } from '@/components/installs/InstallCronOfflineBanner'
import { RemovedFromAppConfigBanner } from '@/components/installs/RemovedFromAppConfig'
import { HistoryPanelButton } from '@/components/layout/HistoryPanelButton'
import { useInstallPage } from '@/hooks/use-install-path'
import { useInstallAppConfig } from '@/hooks/use-install-app-config'
import { getInstallAction, getInstallState } from '@/lib'
import { isActionInAppConfig } from '@/utils/app-config-membership'
import { InstallActionDetail } from './InstallActionDetail'

export const InstallActionDetailContainer = () => {
  const { actionId } = useParams()
  const { org, install, href } = useInstallPage()

  const { data: action, isLoading } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['install-action', org?.id, install?.id, actionId],
    queryFn: () =>
      getInstallAction({
        orgId: org.id,
        installId: install.id,
        actionId: actionId!,
        limit: 10,
        offset: 0,
      }),
    enabled: !!org?.id && !!install?.id && !!actionId,
    refetchInterval: 20000,
  })

  const { data: installState } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['install-state', org?.id, install?.id],
    queryFn: () => getInstallState({ orgId: org.id, installId: install.id }),
    enabled: !!org?.id && !!install?.id,
  })

  const { appConfig } = useInstallAppConfig()
  const removed = !!appConfig && !isActionInAppConfig(appConfig, actionId)

  const installActionBreakGlassRole =
    action?.action_workflow?.configs?.[0]?.break_glass_role_arn
  const breakGlassRoleArns =
    installState?.install_stack?.outputs?.break_glass_role_arns
  const kubeConfigEnabled =
    action?.action_workflow?.configs?.[0]?.enable_kube_config
  const actionImage = action?.action_workflow?.configs?.[0]?.image

  const history = (
    <InstallActionRunTimeline
      actionId={actionId!}
      actionName={action?.action_workflow?.name ?? ''}
      shouldPoll
    />
  )

  const actionTriggers = action?.action_workflow?.configs?.[0]?.triggers
  const manualTrigger = actionTriggers?.find((t) => t.type === 'manual')
  const hasCronSchedule = !!actionTriggers?.some((t) => t.type === 'cron')
  const lastRun = action?.runs?.[0]

  return (
    <InstallActionDetail
      isLoading={isLoading}
      title={action?.action_workflow?.name}
      actionWorkflowId={action?.action_workflow_id}
      identity={
        action?.id ? (
          <AdminDashboardLink
            path={`/queues?owner_id=${action.id}`}
            label="Admin panel"
          />
        ) : null
      }
      historyButton={
        <HistoryPanelButton title="Run history" history={history} />
      }
      banners={
        <>
          {removed ? <RemovedFromAppConfigBanner kind="action" /> : null}
          <InstallCronOfflineBanner
            runnerStatus={install?.runner_status}
            kind="action"
            hasCronSchedule={hasCronSchedule}
            orgId={org?.id}
            installId={install?.id}
          />
        </>
      }
      removed={removed}
      hasManualTrigger={!!manualTrigger}
      manualRunButton={
        action?.action_workflow ? (
          <InstallActionManualRunButton
            action={action.action_workflow}
            actionConfigId={action.action_workflow.configs![0].id}
            variant="primary"
          >
            Run action
            <Icon variant="PlayIcon" />
          </InstallActionManualRunButton>
        ) : null
      }
      lastRun={lastRun}
      kubeConfigEnabled={!!kubeConfigEnabled?.bool}
      timeout={action?.action_workflow?.configs?.[0]?.timeout}
      actionImage={actionImage}
      triggers={actionTriggers}
      triggerComponentPath={(trigger) =>
        trigger?.component_id
          ? href(`/components/${trigger.component_id}`)
          : undefined
      }
      lastTriggerType={lastRun?.triggered_by_type}
      lastTriggerComponentName={lastRun?.run_env_vars?.COMPONENT_NAME}
      lastTriggerComponentPath={href(
        `/components/${lastRun?.run_env_vars?.COMPONENT_ID}`
      )}
      installActionBreakGlassRole={installActionBreakGlassRole}
      breakGlassRoleArn={
        installActionBreakGlassRole
          ? breakGlassRoleArns?.[installActionBreakGlassRole]
          : undefined
      }
      executionRole={action?.action_workflow?.configs?.[0]?.role}
      steps={action?.action_workflow?.configs?.[0]?.steps ?? []}
    />
  )
}
