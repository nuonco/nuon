export default {
  title: 'Features / Pull requests / Run detail',
}

import { PullRequestRunDetail } from './PullRequestRunDetail'
import {
  failedRun,
  HEAD_SHA,
  queuedRun,
  runningRun,
  succeededRun,
} from '../pull-request.fixtures'

const Detail = (
  props: Partial<Parameters<typeof PullRequestRunDetail>[0]>
) => (
  <PullRequestRunDetail
    headSha={HEAD_SHA}
    repo="acme/payments"
    baseRef="main"
    orgId="org-1"
    appId="app-1"
    {...props}
  />
)

export const Running = () => <Detail workflow={runningRun} />

export const Succeeded = () => <Detail workflow={succeededRun} />

export const Failed = () => <Detail workflow={failedRun} />

export const Queued = () => <Detail workflow={queuedRun} />

export const NotFound = () => <Detail />
