export default {
  title: 'Playground / DAG rows / Branch runs',
}

import { BranchRunReplay, BranchRunRows } from './BranchRunRows'
import {
  awaitingApproval,
  installFailed,
  postDeployRunbooks,
  rollingOut,
} from './branch-run-fixtures'

export const RollingOut = () => (
  <BranchRunRows fixture={rollingOut()} initialSelectedId="step-8" />
)
RollingOut.storyName = 'Rolling out'

export const AwaitingPlanApproval = () => (
  <BranchRunRows fixture={awaitingApproval()} initialSelectedId="step-7" />
)
AwaitingPlanApproval.storyName = 'Awaiting plan approval'

export const InstallFailed = () => <BranchRunRows fixture={installFailed()} />
InstallFailed.storyName = 'Install failed'

export const PostDeployRunbooks = () => (
  <BranchRunRows fixture={postDeployRunbooks()} />
)
PostDeployRunbooks.storyName = 'Post-deploy runbooks'

export const ExpandedInstall = () => (
  <BranchRunRows
    fixture={rollingOut()}
    initialExpandedId="grp-early:inst-early-5"
    initialSelectedId="grp-early:inst-early-5"
  />
)
ExpandedInstall.storyName = 'Expanded install workflow'

export const ExpandedFailedInstall = () => (
  <BranchRunRows
    fixture={installFailed()}
    initialExpandedId="grp-early:inst-early-6"
  />
)
ExpandedFailedInstall.storyName = 'Expanded failed install'

export const AllInstalls = () => (
  <BranchRunRows fixture={rollingOut()} maxInstallRows={100} />
)
AllInstalls.storyName = 'Expanded installs'

export const Replay = () => <BranchRunReplay />
