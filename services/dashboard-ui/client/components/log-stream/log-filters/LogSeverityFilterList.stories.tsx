export default {
  title: 'Features / Logs / Log filters / Severity list',
}

import { useState } from 'react'
import {
  DEFAULT_LOG_SEVERITIES,
  type TLogSeverity,
} from '@/providers/dashboard-preferences-provider'
import { LogSeverityFilterList } from './LogSeverityFilterList'

const Demo = ({ initial }: { initial: TLogSeverity[] }) => {
  const [selected, setSelected] = useState(() => new Set(initial))
  const isDefault =
    selected.size === DEFAULT_LOG_SEVERITIES.length &&
    DEFAULT_LOG_SEVERITIES.every((severity) => selected.has(severity))

  return (
    <div className="w-64">
      <LogSeverityFilterList
        selectedSeverities={selected}
        onToggle={(severity) => {
          const next = new Set(selected)
          if (next.has(severity)) {
            if (next.size <= 1) return
            next.delete(severity)
          } else {
            next.add(severity)
          }
          setSelected(next)
        }}
        onOnly={(severity) => {
          if (selected.size === 1 && selected.has(severity)) {
            setSelected(new Set(DEFAULT_LOG_SEVERITIES))
            return
          }
          setSelected(new Set([severity]))
        }}
        onReset={() => setSelected(new Set(DEFAULT_LOG_SEVERITIES))}
        showReset={!isDefault}
      />
    </div>
  )
}

export const Default = () => <Demo initial={[...DEFAULT_LOG_SEVERITIES]} />

export const AllSelected = () => (
  <Demo initial={['Trace', 'Debug', 'Info', 'Warn', 'Error', 'Fatal']} />
)

export const ErrorsOnly = () => <Demo initial={['Error']} />
