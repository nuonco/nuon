import { useState } from 'react'
import { Button } from '@/components/common/Button'
import { Text } from '@/components/common/Text'
import { Select } from '@/components/common/form/Select'
import { ResourceDistribution } from './ResourceDistribution'
import { matchingInstalls, scenarios } from './ResourceDistribution.fixtures'
import type { TResource } from './distribution'

export default { title: 'Features / Fleet / Resource distribution' }

type TScenario = keyof typeof scenarios

const DistributionStory = ({
  initial = '4 runs',
  heatmap = false,
}: {
  initial?: TScenario
  heatmap?: boolean
}) => {
  const [scenario, setScenario] = useState(initial)
  const initialView = heatmap ? 'heatmap' : 'bars'
  const [view, setView] = useState<'bars' | 'heatmap'>(initialView)
  const [revision, setRevision] = useState(0)
  const { distribution, details } = scenarios[scenario]
  const [expanded, setExpanded] = useState<TResource>(() =>
    details(distribution.resources[3])
  )
  const reset = (next: TScenario) => {
    setScenario(next)
    const example = scenarios[next]
    setExpanded(example.details(example.distribution.resources[3]))
    setRevision((value) => value + 1)
  }
  return (
    <div className="max-w-3xl mx-auto">
      <ResourceDistribution
        key={revision}
        title="Production"
        distribution={distribution}
        expanded={expanded}
        view={view}
        onViewChange={setView}
        onExpand={(row) => setExpanded(row && details(row))}
        controls={
          <>
            <div className="w-40">
              <Select
                aria-label="Example data"
                value={scenario}
                onChange={(value) => reset(value as TScenario)}
                options={Object.keys(scenarios).map((value) => ({
                  value,
                  label: value,
                }))}
              />
            </div>
            <Button
              variant="ghost"
              onClick={() => {
                setView(initialView)
                reset(initial)
              }}
            >
              Reset
            </Button>
          </>
        }
        renderInstalls={(resource, id) => (
          <div className="grid grid-cols-2 sm:grid-cols-5 gap-1 max-h-32 overflow-auto">
            {matchingInstalls(resource, id).map((name) => (
              <Text key={name} variant="subtext" family="mono">
                {name}
              </Text>
            ))}
          </div>
        )}
      />
    </div>
  )
}

export const Distribution = () => <DistributionStory />
export const Heatmap = () => <DistributionStory heatmap />
export const SparseTail = () => <DistributionStory initial="12 runs" />
export const MissingData = () => <DistributionStory initial="Missing data" />
export const Empty = () => <DistributionStory initial="Empty" />
