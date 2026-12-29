export default {
  title: 'Features / Apps / Install syncs',
}

import { Button } from '@/components/common/Button'
import { Text } from '@/components/common/Text'
import { AppInstallSyncs } from './AppInstallSyncs'

export const WithoutConfig = () => (
  <AppInstallSyncs
    actions={<Button variant="primary">Sync now</Button>}
    timeline={<Text theme="neutral">Timeline placeholder</Text>}
  />
)

export const WithConfig = () => (
  <AppInstallSyncs
    actions={<Button variant="primary">Sync now</Button>}
    installsConfig={{
      source: 'config',
      repo: 'acme/platform',
      branch: 'main',
      directory: 'installs',
    }}
    timeline={<Text theme="neutral">Timeline placeholder</Text>}
  />
)
