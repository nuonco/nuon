export default {
  title: 'Features / Installs / Current inputs',
}

import { Button } from '@/components/common/Button'
import { CurrentInputs } from './CurrentInputs'

const filterDefaults = {
  search: '',
  setSearch: () => {},
  attributeFilters: [],
  sourceFilters: [],
  setAttributeFilters: () => {},
  setSourceFilters: () => {},
  toggleAttribute: () => {},
  toggleSource: () => {},
  clearAllFilters: () => {},
  clearAll: () => {},
  filterCount: 0,
  hasActiveSearch: false,
  hasActiveFilters: false,
  filteredGroups: [],
  filteredFlatInputs: [] as Array<[string, string]>,
}

export const Empty = () => (
  <CurrentInputs
    {...filterDefaults}
    actions={<Button variant="secondary">Edit inputs</Button>}
  />
)

export const WithGroups = () => (
  <CurrentInputs
    {...filterDefaults}
    actions={<Button variant="secondary">Edit inputs</Button>}
    hasConfig
    redacted={{ region: 'us-west-2', account_id: '000000000000' }}
    filteredGroups={[
      {
        id: 'group-cloud',
        name: 'cloud',
        display_name: 'Cloud',
        description: 'Where this install runs.',
        app_inputs: [
          {
            name: 'region',
            display_name: 'Region',
            default: 'us-east-1',
          },
          {
            name: 'account_id',
            display_name: 'AWS account',
          },
        ],
      },
    ]}
  />
)

export const PhoneHomeAuth = () => (
  <CurrentInputs
    {...filterDefaults}
    phoneHomeAuthEnabled
    cloudMetadata={{
      target_account_id: '000000000000',
      observed_account_id: '000000000000',
      target_source: 'install_input',
    }}
    phoneHomeAuth={{
      provisioned_at: '2024-01-15T12:00:00Z',
      last_verified_at: '2024-06-01T08:30:00Z',
    }}
    hasInputs
    redacted={{ region: 'us-west-2' }}
    filteredFlatInputs={[['region', 'us-west-2']]}
  />
)
