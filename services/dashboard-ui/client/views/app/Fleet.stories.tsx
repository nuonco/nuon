export default {
  title: 'Views / Apps / Fleet',
  meta: { fullBleed: true, installViews: true },
}

import { InstallView } from '@/views/install/InstallView'
import { appFixture, appPath } from './app-fixtures'
import { interactiveFleetBulkMoveFixture } from './fleet-bulk-move-fixture'

const page = (state: string, query = '') => (
  <InstallView
    fixture={appFixture(state)}
    path={`${appPath()}${query}`}
  />
)

export const Table = () => page('fleet')

export const Board = () => page('fleet', '?view=board')

export const Filtered = () => page('fleet-filtered', '?health=degraded')

export const FilteredBoard = () =>
  page('fleet-filtered', '?health=degraded&view=board')

export const NoMatches = () => page('fleet-no-matches', '?rollout=behind')

export const NoAppBranches = () => page('fleet-empty')

export const BranchesWithoutInstalls = () => page('fleet-no-installs')

export const BranchesWithoutInstallsBoard = () =>
  page('fleet-no-installs', '?view=board')

export const Loading = () => page('fleet-loading')

export const BulkMove = () => (
  <InstallView
    fixture={interactiveFleetBulkMoveFixture()}
    path={appPath()}
  />
)