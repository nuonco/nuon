export default {
  title: 'Features / Actions / App action detail',
}

import { AppActionDetail } from './AppActionDetail'

export const Loading = () => <AppActionDetail isLoading title="Backup" />

export const WithConfig = () => (
  <AppActionDetail
    title="Backup"
    actionId="act-1"
    config={{
      id: 'cfg-1',
      timeout: 300000000000,
      enable_kube_config: { bool: true },
      image: 'acme/backup:2.0.0',
      triggers: [
        {
          id: 'trig-1',
          type: 'manual',
        },
      ],
      steps: [
        { id: 'step-1', name: 'Snapshot', idx: 0 },
        { id: 'step-2', name: 'Upload', idx: 1 },
      ],
    }}
    steps={[
      { id: 'step-1', name: 'Snapshot', idx: 0 },
      { id: 'step-2', name: 'Upload', idx: 1 },
    ]}
  />
)
