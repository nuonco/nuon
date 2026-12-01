import { useQuery } from '@tanstack/react-query'
import { useOrg } from '@/hooks/use-org'
import { getDeploy, getInstallActionRun, getInstallSandboxRun } from '@/lib'
import type {
  TDeploy,
  TInstallActionRun,
  TSandboxRun,
  TWorkflowStep,
} from '@/types'

export const useStepLogStreamId = (step: TWorkflowStep, enabled: boolean) => {
  const { org } = useOrg()
  const target = step.step_target_type
  const orgId = org?.id
  const installId = step.owner_id
  const targetId = step.step_target_id
  const polling = enabled && !step.finished

  const deploy = useQuery<TDeploy>({
    queryKey: ['deploy', orgId, installId, targetId],
    queryFn: () =>
      getDeploy({
        orgId: orgId!,
        installId: installId!,
        deployId: targetId!,
      }),
    enabled:
      enabled &&
      target === 'install_deploys' &&
      !!orgId &&
      !!installId &&
      !!targetId,
    refetchInterval: polling ? 2000 : false,
  })

  const action = useQuery<TInstallActionRun>({
    queryKey: ['action-run', orgId, installId, targetId],
    queryFn: () =>
      getInstallActionRun({
        orgId: orgId!,
        installId: installId!,
        runId: targetId!,
      }),
    enabled:
      enabled &&
      target === 'install_action_workflow_runs' &&
      !!orgId &&
      !!installId &&
      !!targetId,
    refetchInterval: polling ? 1500 : false,
  })

  const sandbox = useQuery<TSandboxRun>({
    queryKey: ['sandbox-run', orgId, targetId],
    queryFn: () =>
      getInstallSandboxRun({ orgId: orgId!, runId: targetId! }),
    enabled:
      enabled && target === 'install_sandbox_runs' && !!orgId && !!targetId,
    refetchInterval: polling ? 2000 : false,
  })

  if (!enabled) return undefined
  if (step.log_stream?.id) return step.log_stream.id
  if (target === 'install_deploys') return deploy.data?.log_stream?.id
  if (target === 'install_action_workflow_runs')
    return action.data?.log_stream?.id
  if (target === 'install_sandbox_runs') return sandbox.data?.log_stream?.id
  return undefined
}
