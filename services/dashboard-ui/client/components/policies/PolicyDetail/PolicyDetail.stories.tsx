export default {
  title: 'Features / Policies / Policy detail',
}

import { PolicyDetail } from './PolicyDetail'

export const Sandbox = () => (
  <PolicyDetail
    appBase="/org-1/apps/app-1"
    policy={{
      id: 'pol-1',
      name: 'sandbox-baseline',
      type: 'sandbox',
      engine: 'opa',
      contents: 'package acme\n\nallow = true',
      created_at: '2024-03-01T12:00:00Z',
    }}
  />
)

export const WithComponents = () => (
  <PolicyDetail
    appBase="/org-1/apps/app-1"
    componentNameToId={{ 'payments-api': 'comp-1', 'payments-db': 'comp-2' }}
    policy={{
      id: 'pol-2',
      name: 'require-labels',
      type: 'helm_chart',
      engine: 'kyverno',
      apply_on_teardown: false,
      components: ['payments-api', 'payments-db', 'unknown-comp'],
      contents: 'apiVersion: kyverno.io/v1\nkind: ClusterPolicy',
      created_at: '2024-03-01T12:00:00Z',
    }}
  />
)
