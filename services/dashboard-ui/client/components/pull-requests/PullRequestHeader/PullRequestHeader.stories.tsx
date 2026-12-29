export default {
  title: 'Features / Pull requests / Header',
}

import { PullRequestHeader } from './PullRequestHeader'
import { source } from '../pull-request.fixtures'

const Header = (props: Partial<Parameters<typeof PullRequestHeader>[0]>) => (
  <PullRequestHeader
    source={source}
    repo="acme/payments"
    baseRef="main"
    onEditConfig={() => {}}
    onRerun={() => {}}
    onViewHistory={() => {}}
    {...props}
  />
)

export const Default = () => <Header />

export const RunsInFlight = () => (
  <Header counts={{ running: 1, queued: 2, outdated: 1 }} />
)

export const RerunBlocked = () => (
  <Header
    counts={{ running: 1, queued: 0, outdated: 0 }}
    rerunDisabledReason="A preview for this commit is already queued or running."
  />
)

export const NeedsInstall = () => <Header needsInput />

export const Loading = () => <Header source={undefined} isLoading />
