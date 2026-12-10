export default {
  title: 'Features / Diffs / Stack diff',
}

import {
  appliedStackVersion,
  customStackAppliedVersion,
  customStackPendingVersion,
  pendingStackVersion,
  stackVersionHistory,
  templateOnlyPendingStackVersion,
  unchangedPendingStackVersion,
} from '@/lib/fixtures/plan-diffs/stack'
import { stackVersionsToDiff } from '@/lib/diffs/stack'
import { StackDiff } from './StackDiff'

export const Default = () => (
  <StackDiff applied={appliedStackVersion} pending={pendingStackVersion} />
)

export const FromVersionHistory = () => (
  <StackDiff {...stackVersionsToDiff(stackVersionHistory)} />
)

export const ExpandedByDefault = () => (
  <StackDiff
    applied={appliedStackVersion}
    pending={pendingStackVersion}
    defaultOpen
  />
)

export const TemplateOnly = () => (
  <StackDiff
    applied={appliedStackVersion}
    pending={templateOnlyPendingStackVersion}
  />
)

export const FirstDeploy = () => <StackDiff pending={pendingStackVersion} />

export const CustomStack = () => (
  <StackDiff
    applied={customStackAppliedVersion}
    pending={customStackPendingVersion}
  />
)

export const NoChanges = () => (
  <StackDiff
    applied={appliedStackVersion}
    pending={unchangedPendingStackVersion}
  />
)

export const NothingToDeploy = () => <StackDiff applied={appliedStackVersion} />

export const Loading = () => <StackDiff loading />
