export default {
  title: 'Features / Workflows / Step details / Step title',
}

import { StepTitle } from './StepTitle'
import type { TWorkflowStep } from '@/types'

const inProgressStep = {
  id: 'step-1',
  name: 'deploy component',
  retried: false,
  status: { status: 'in-progress' },
} as TWorkflowStep

const retriedStep = {
  ...inProgressStep,
  retried: true,
} as TWorkflowStep

const succeededStep = {
  ...inProgressStep,
  status: { status: 'success' },
} as TWorkflowStep

const eventWaitStep = {
  ...succeededStep,
  name: 'wait-for-release-approval',
  links: {
    event_wait: {
      trigger_id: 'trigger-1',
      trigger_name: 'release-approval-http',
      event_types: ['release.approved'],
      status: 'matched',
    },
  },
} as TWorkflowStep

export const InProgress = () => <StepTitle step={inProgressStep} />

export const Retried = () => <StepTitle step={retriedStep} />

export const Succeeded = () => <StepTitle step={succeededStep} />

export const EventWait = () => <StepTitle step={eventWaitStep} />

// A run from before the "package app version" rename keeps the old step
// name in history. Both render with the new label.
const historicalBuildStep = {
  ...succeededStep,
  name: 'building components and sandbox',
} as TWorkflowStep

const renamedBuildStep = {
  ...succeededStep,
  name: 'package app version',
} as TWorkflowStep

export const HistoricalBuildStepName = () => (
  <StepTitle step={historicalBuildStep} />
)

export const RenamedBuildStepName = () => <StepTitle step={renamedBuildStep} />
