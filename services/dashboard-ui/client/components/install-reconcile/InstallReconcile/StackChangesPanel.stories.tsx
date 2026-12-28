import { PanelStory } from '@/components/__stories__/helpers'
import { StackChangesPanel } from './StackChangesPanel'
import {
  branchRun,
  stackDiffSections,
  stackResource,
} from './reconcile-story-fixtures'

export default { title: 'Features / Installs / Reconcile / Stack changes' }

const desired = branchRun({
  run_id: 'abr-stack-1',
  sha: 'aa11bb22cc',
  message: 'Widen runner permissions',
})

export const Default = () => (
  <PanelStory label="Open stack changes">
    <StackChangesPanel
      stack={stackResource()}
      desiredRun={desired}
      desiredHref="#/branch-runs/abr-stack-1"
      sections={stackDiffSections()}
      isSuccess
    />
  </PanelStory>
)

export const NoDifferences = () => (
  <PanelStory label="Open empty stack changes">
    <StackChangesPanel
      stack={stackResource()}
      desiredRun={desired}
      desiredHref="#/branch-runs/abr-stack-1"
      sections={[]}
      isSuccess
    />
  </PanelStory>
)

export const InferredApplied = () => (
  <PanelStory label="Open inferred stack changes">
    <StackChangesPanel
      stack={stackResource({
        stack: {
          desired_version_status: 'awaiting-user-run',
          applied_version_source: 'inferred',
        },
      })}
      desiredRun={desired}
      desiredHref="#/branch-runs/abr-stack-1"
      sections={stackDiffSections()}
      isSuccess
    />
  </PanelStory>
)

export const Loading = () => (
  <PanelStory label="Open loading stack changes">
    <StackChangesPanel
      stack={stackResource()}
      desiredRun={desired}
      desiredHref="#/branch-runs/abr-stack-1"
      sections={[]}
      isLoading
    />
  </PanelStory>
)

export const LoadError = () => (
  <PanelStory label="Open stack changes error">
    <StackChangesPanel
      stack={stackResource()}
      desiredRun={desired}
      desiredHref="#/branch-runs/abr-stack-1"
      sections={[]}
      isError
    />
  </PanelStory>
)

export const NoDesiredRun = () => (
  <PanelStory label="Open stack changes without run">
    <StackChangesPanel
      stack={stackResource()}
      sections={stackDiffSections()}
      isSuccess
    />
  </PanelStory>
)
