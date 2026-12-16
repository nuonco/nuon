import { useQueryClient } from '@tanstack/react-query'
import { Text } from '@/components/common/Text'
import { Toast } from '@/components/surfaces/Toast'
import {
  StepDetailPanel,
  getStepPanelDetails,
  getStepPanelSize,
} from '@/components/workflows/step-details/StepDetailPanel'
import { useInstallPage } from '@/hooks/use-install-path'
import { useSurfaces } from '@/hooks/use-surfaces'
import { useToast } from '@/hooks/use-toast'
import { workflowStepQuery } from '@/hooks/use-workflow-step'

export const useReconcileStep = () => {
  const { org, install } = useInstallPage()
  const { addPanel } = useSurfaces()
  const { addToast } = useToast()
  const queryClient = useQueryClient()
  return async (workflowId: string, stepId: string, readOnly = false) => {
    if (!org?.id) return
    const step = await queryClient
      .fetchQuery(workflowStepQuery(org.id, workflowId, stepId))
      .catch((err: { error?: string; description?: string }) => {
        addToast(
          <Toast heading="Step load failed" theme="error">
            <Text>
              {err?.description ||
                err?.error ||
                'Unable to load the step. Try again.'}
            </Text>
          </Toast>
        )
      })
    if (!step) return
    addPanel(
      <StepDetailPanel
        panelKey={step.id}
        initStep={step}
        installId={install?.id}
        size={getStepPanelSize(step)}
        readOnly={readOnly}
        shouldPoll={!readOnly}
      >
        {getStepPanelDetails(step)}
      </StepDetailPanel>,
      step.id
    )
  }
}
