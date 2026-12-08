export default {
  title: 'Playground / DAG rows / App config',
}

import { AppConfigRows } from './AppConfigRows'
import { acmeComponents, acmeInstallComponents } from './app-config-fixtures'

export const Components = () => <AppConfigRows components={acmeComponents} />

export const ComponentsSelected = () => (
  <AppConfigRows components={acmeComponents} initialSelectedId="api" />
)
ComponentsSelected.storyName = 'Components selected'

export const InstallState = () => (
  <AppConfigRows
    components={acmeInstallComponents}
    mode="install"
    initialSelectedId="database"
  />
)
InstallState.storyName = 'Install state'
