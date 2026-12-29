export default {
  title: 'Features / Installs / Runbooks / Row actions',
}

import { InstallRunbookRowActions } from './InstallRunbookRowActions'

const noop = () => undefined

export const WithReadme = () => (
  <InstallRunbookRowActions
    hasReadme
    onRun={noop}
    onViewConfig={noop}
    onViewHistory={noop}
    onViewReadme={noop}
    runbookId="rb-1"
  />
)

export const WithoutReadme = () => (
  <InstallRunbookRowActions
    hasReadme={false}
    onRun={noop}
    onViewConfig={noop}
    onViewHistory={noop}
    onViewReadme={noop}
    runbookId="rb-1"
  />
)
