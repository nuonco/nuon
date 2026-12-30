'use client'

import { Badge } from '@/components/common/Badge'
import { Dropdown } from '@/components/common/Dropdown'
import { Icon } from '@/components/common/Icon'
import { Menu } from '@/components/common/Menu'
import type { TLogFiltersProps } from '@/hooks/use-log-filters'
import { LogSeverityFilterList } from './LogSeverityFilterList'

interface ILogSeverityDropdown {
  filters: TLogFiltersProps
}

export const LogSeverityDropdown = ({ filters }: ILogSeverityDropdown) => {
  const {
    selectedSeverities,
    handleSeverityInputToggle,
    handleSeverityButtonClick,
    handleSeverityReset,
    severityStats,
  } = filters

  const showCount = !severityStats.isDefault && selectedSeverities.size > 0

  return (
    <Dropdown
      buttonText={
        <span className="flex items-center gap-2">
          Severity
          {showCount ? (
            <Badge size="sm" theme="info">
              {selectedSeverities.size}
            </Badge>
          ) : null}
        </span>
      }
      icon={<Icon variant="FunnelIcon" size="14" />}
      iconAlignment="left"
      id="log-severity-filter"
      alignment="right"
      closeOnBlur={false}
    >
      <Menu className="min-w-56">
        <LogSeverityFilterList
          selectedSeverities={selectedSeverities}
          onToggle={(severity) => handleSeverityInputToggle(severity)}
          onOnly={(severity) => handleSeverityButtonClick(severity)}
          onReset={handleSeverityReset}
          showReset={showCount}
        />
      </Menu>
    </Dropdown>
  )
}
