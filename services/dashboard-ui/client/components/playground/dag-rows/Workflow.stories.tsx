export default {
  title: 'Playground / DAG rows / Workflow',
}

import { WorkflowReplay, WorkflowRunRows } from './WorkflowRunRows'

export const Provision = () => <WorkflowRunRows variant="provision" />

export const Failed = () => (
  <WorkflowRunRows variant="provision-failed" initialSelectedId="step-7" />
)

export const InProgress = () => (
  <WorkflowRunRows variant="provision-running" initialSelectedId="step-11" />
)
InProgress.storyName = 'In progress'

export const ReplayProvision = () => <WorkflowReplay variant="provision" />
ReplayProvision.storyName = 'Replay provision'

export const ReplayFailed = () => <WorkflowReplay variant="provision-failed" />
ReplayFailed.storyName = 'Replay failed'
