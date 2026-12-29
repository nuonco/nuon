export default {
  title: 'Features / Components / Component detail',
}

import { ComponentDetail } from './ComponentDetail'

export const Loading = () => (
  <ComponentDetail isLoadingComponent isLoadingConfig />
)

export const Empty = () => (
  <ComponentDetail
    component={{ id: 'comp-1', name: 'payments-api', type: 'helm_chart' }}
  />
)

export const WithConfig = () => (
  <ComponentDetail
    component={{ id: 'comp-1', name: 'payments-api', type: 'helm_chart' }}
    config={{
      id: 'cfg-1',
      component_id: 'comp-1',
      toggleable: true,
      default_enabled: true,
      component_dependency_ids: ['comp-2'],
    }}
    dependentIds={['comp-3']}
  />
)
