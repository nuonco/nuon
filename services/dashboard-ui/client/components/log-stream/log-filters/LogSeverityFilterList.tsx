import { Button } from '@/components/common/Button'
import { CheckboxInputWithButton } from '@/components/common/form/CheckboxInput'
import { Text } from '@/components/common/Text'
import type { TLogSeverity } from '@/providers/dashboard-preferences-provider'
import { cn } from '@/utils/classnames'
import { getSeverityBorderClasses } from '@/utils/log-stream-utils'

export const LOG_SEVERITY_OPTIONS: {
  label: TLogSeverity
  value: number
}[] = [
  { label: 'Trace', value: 4 },
  { label: 'Debug', value: 8 },
  { label: 'Info', value: 12 },
  { label: 'Warn', value: 16 },
  { label: 'Error', value: 20 },
  { label: 'Fatal', value: 24 },
]

export interface ILogSeverityFilterList {
  selectedSeverities: Set<string>
  onToggle: (severity: TLogSeverity) => void
  onOnly: (severity: TLogSeverity) => void
  onReset?: () => void
  showReset?: boolean
  className?: string
}

export const LogSeverityFilterList = ({
  selectedSeverities,
  onToggle,
  onOnly,
  onReset,
  showReset = false,
  className,
}: ILogSeverityFilterList) => (
  <div className={cn('flex flex-col', className)}>
    {LOG_SEVERITY_OPTIONS.map((severity) => {
      const checked = selectedSeverities.has(severity.label)
      const isOnlySelected = selectedSeverities.size === 1 && checked
      return (
        <CheckboxInputWithButton
          key={severity.label}
          className={cn(
            'w-full border-l-4 pl-2 pr-0',
            getSeverityBorderClasses(severity.value, 'l')
          )}
          name={severity.label}
          value={severity.label}
          checked={checked}
          onChange={() => onToggle(severity.label)}
          buttonProps={{
            className:
              '!p-1 flex items-center justify-between group w-full !rounded-sm',
            variant: 'ghost',
            type: 'button',
            value: severity.label,
            onClick: () => onOnly(severity.label),
            children: (
              <>
                <Text variant="body" weight="strong">
                  {severity.label}
                </Text>
                <Text
                  variant="subtext"
                  theme="neutral"
                  className="ml-2 opacity-0 group-hover:opacity-100"
                >
                  {isOnlySelected ? 'Reset' : 'Only'}
                </Text>
              </>
            ),
          }}
        />
      )
    })}
    {showReset && onReset ? (
      <>
        <hr />
        <Button variant="ghost" onClick={onReset}>
          Reset
        </Button>
      </>
    ) : null}
  </div>
)
