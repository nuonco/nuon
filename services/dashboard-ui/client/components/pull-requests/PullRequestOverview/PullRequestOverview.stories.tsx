export default {
  title: 'Features / Pull requests / Overview',
}

import { TemplateChangesContent } from '@/components/branches/ConfigChanges'
import { PullRequestOverview } from './PullRequestOverview'
import {
  failedRun,
  HEAD_SHA,
  mockDiff,
  outdatedRunningRun,
  queuedRun,
  runningRun,
  source,
  succeededRun,
} from '../pull-request.fixtures'

const PATH = '/org-1/apps/app-1/branches/br-1/pull-requests/128'

const changes = (
  <TemplateChangesContent
    sections={mockDiff}
    previousSha="9f2c1ab"
    sha={HEAD_SHA.slice(0, 7)}
  />
)

const Overview = (props: Partial<Parameters<typeof PullRequestOverview>[0]>) => (
  <PullRequestOverview
    source={source}
    repo="acme/payments"
    baseRef="main"
    pullRequestPath={PATH}
    {...props}
  />
)

export const Running = () => (
  <Overview workflows={[runningRun]} changes={changes} />
)

export const Succeeded = () => (
  <Overview workflows={[succeededRun]} changes={changes} />
)

export const FailedBuild = () => <Overview workflows={[failedRun]} />

export const Queued = () => <Overview workflows={[queuedRun]} />

export const OtherRunsInProgress = () => (
  <Overview
    workflows={[queuedRun, outdatedRunningRun, succeededRun]}
    changes={changes}
  />
)

export const OutdatedRun = () => (
  <Overview
    source={{ ...source, head_sha: 'ffff0000aaaa1111bbbb2222cccc3333dddd4444' }}
    workflows={[succeededRun]}
  />
)

export const NoRuns = () => <Overview workflows={[]} />

export const NoRunsNeedsInstall = () => (
  <Overview workflows={[]} needsInput onEditConfig={() => {}} />
)

export const Loading = () => <Overview isLoading />
