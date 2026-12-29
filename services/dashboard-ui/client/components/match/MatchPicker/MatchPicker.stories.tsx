import { useState } from 'react'
import { MatchPicker } from './MatchPicker'
import type { SubscriptionMatch } from '../types'

const mockAppOptions = [
  { value: 'app_acme', label: 'Acme' },
  { value: 'app_payments', label: 'Payments' },
]

export default { title: 'Features / Match / Match picker' }

const Story = ({ initial }: { initial?: SubscriptionMatch }) => {
  const [value, setValue] = useState<SubscriptionMatch | undefined>(initial)
  return (
    <div className="max-w-lg p-4">
      <MatchPicker
        value={value}
        onChange={setValue}
        appOptions={mockAppOptions}
      />
      <pre className="mt-4 text-xs bg-black/5 p-2 rounded">
        {JSON.stringify(value ?? null, null, 2)}
      </pre>
    </div>
  )
}

export const Default = () => <Story />

export const PreselectedInstallIds = () => (
  <Story
    initial={{
      installs: { ids: ['inst_a', 'inst_b', 'inst_c'] },
    }}
  />
)

export const PreselectedComponentsByLabels = () => (
  <Story
    initial={{
      components: {
        selector: { match_labels: { env: 'prod', tier: 'critical' } },
      },
    }}
  />
)

export const PreselectedInstallsExcludeOnly = () => (
  <Story
    initial={{
      installs: {
        selector: { not_match_labels: { env: 'stage' } },
      },
    }}
  />
)

export const PreselectedInstallsIncludeAndExclude = () => (
  <Story
    initial={{
      installs: {
        selector: {
          match_labels: { env: 'prod' },
          not_match_labels: { canary: '*' },
        },
      },
    }}
  />
)

export const PreselectedActionsAny = () => (
  <Story initial={{ actions: {} }} />
)

export const PreselectedComponentIds = () => (
  <Story initial={{ components: { ids: ['comp_a', 'comp_b'] } }} />
)

export const Disabled = () => (
  <div className="max-w-lg p-4">
    <MatchPicker
      value={{ installs: { ids: ['inst_a'] } }}
      onChange={() => {}}
      appOptions={mockAppOptions}
      disabled
    />
  </div>
)
