export default {
  title: 'Features / Pull requests / Runs',
}

import type { ReactNode } from 'react'
import { WorkflowApprovalsContext } from '@/providers/workflow-approvals-provider'
import { PullRequestRuns } from './PullRequestRuns'
import {
  cancelledRun,
  failedRun,
  HEAD_SHA,
  outdatedRunningRun,
  queuedRun,
  runningRun,
  succeededRun,
} from '../pull-request.fixtures'

const ApprovalsProvider = ({ children }: { children: ReactNode }) => (
  <WorkflowApprovalsContext.Provider
    value={{ approvals: [], isLoading: false, refresh: () => {} }}
  >
    {children}
  </WorkflowApprovalsContext.Provider>
)

const Runs = (props: Partial<Parameters<typeof PullRequestRuns>[0]>) => (
  <ApprovalsProvider>
    <PullRequestRuns
      workflows={[]}
      headSha={HEAD_SHA}
      orgId="org-1"
      pullRequestPath="/org-1/apps/app-1/branches/br-1/pull-requests/128"
      {...props}
    />
  </ApprovalsProvider>
)

export const WithQueuedAndRunning = () => (
  <Runs
    workflows={[
      queuedRun,
      runningRun,
      outdatedRunningRun,
      succeededRun,
      failedRun,
      cancelledRun,
    ]}
  />
)

export const FinishedOnly = () => (
  <Runs workflows={[succeededRun, failedRun, cancelledRun]} />
)

export const NoRuns = () => <Runs />

export const Loading = () => <Runs isLoading />
