export default {
  title: 'Features / Pull requests / Preview run summary',
}

import { PreviewRunSummary } from './PreviewRunSummary'
import {
  failedRun,
  HEAD_SHA,
  outdatedRunningRun,
  queuedRun,
  runningRun,
  succeededRun,
} from '../pull-request.fixtures'

const props = { headSha: HEAD_SHA, repo: 'acme/payments' }

export const Running = () => <PreviewRunSummary workflow={runningRun} {...props} />

export const Queued = () => <PreviewRunSummary workflow={queuedRun} {...props} />

export const Succeeded = () => (
  <PreviewRunSummary workflow={succeededRun} {...props} />
)

export const Failed = () => <PreviewRunSummary workflow={failedRun} {...props} />

export const Outdated = () => (
  <PreviewRunSummary workflow={outdatedRunningRun} {...props} />
)

export const Loading = () => <PreviewRunSummary isLoading {...props} />
