import { useEffect, type ReactNode } from 'react'
import { useForm } from '@tanstack/react-form'
import { z } from 'zod'
import { Button } from '@/components/common/Button'
import { FormRadioGroup } from '@/components/common/form/FormRadioGroup'
import { FormToggle } from '@/components/common/form/FormToggle'
import { Tabs } from '@/components/common/Tabs'
import { Text } from '@/components/common/Text'
import { ToggleButton } from '@/components/common/ToggleButton'
import { LogSeverityFilterList } from '@/components/log-stream/log-filters/LogSeverityFilterList'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import {
  DEFAULT_LOG_SEVERITIES,
  type TDiffView,
  type TDiffViewer,
  type TDiffWrap,
  type TLogSeverity,
  type TLogSort,
  type TLogView,
  type TPlanSections,
  type TTableVersion,
} from '@/providers/dashboard-preferences-provider'
import type { TThemePreference } from '@/providers/theme-provider'

const THEME_OPTIONS: Array<{
  value: TThemePreference
  label: string
  swatch: string
}> = [
  {
    value: 'system',
    label: 'System',
    swatch: 'linear-gradient(145deg, #f4f4f5 0%, #8a8a90 46%, #141416 100%)',
  },
  {
    value: 'light',
    label: 'Light',
    swatch: 'linear-gradient(145deg, #ffffff 0%, #d9f6fd 52%, #4cc9f0 100%)',
  },
  {
    value: 'dark',
    label: 'Dark',
    swatch: 'linear-gradient(145deg, #101012 0%, #1a4554 52%, #4cc9f0 100%)',
  },
  {
    value: 'classic',
    label: 'Classic',
    swatch: 'linear-gradient(145deg, #1a1220 0%, #5b2d84 52%, #c084fc 100%)',
  },
  {
    value: 'high-contrast',
    label: 'High contrast',
    swatch: 'linear-gradient(145deg, #0000aa 0%, #2f2fe0 42%, #ffff66 100%)',
  },
  {
    value: 'monochrome',
    label: 'Monochrome',
    swatch: 'linear-gradient(145deg, #0a0a0a 0%, #f5f5f5 58%, #4cc9f0 100%)',
  },
]

const TABS = {
  appearance: 'Appearance',
  display: 'Display',
  beta: 'Beta features',
}

const LOG_SEVERITY_ENUM = z.enum([
  'Trace',
  'Debug',
  'Info',
  'Warn',
  'Error',
  'Fatal',
])

const sectionLabel = (label: string) => (
  <Text variant="body" weight="strong">
    {label}
  </Text>
)

const sectionDescription = (description: string) => (
  <Text variant="subtext" theme="neutral">
    {description}
  </Text>
)

const preferencesSchema = z.object({
  theme: z.enum([
    'system',
    'light',
    'dark',
    'classic',
    'high-contrast',
    'monochrome',
  ]),
  showIds: z.boolean(),
  installsTab: z.boolean(),
  statusBar: z.boolean(),
  newTables: z.boolean(),
  newDiffViewer: z.boolean(),
  diffView: z.enum(['unified', 'split']),
  wrapLines: z.boolean(),
  planSections: z.enum(['collapsed', 'expanded']),
  logSort: z.enum(['asc', 'desc']),
  logView: z.enum(['structured', 'raw']),
  logSystemLogs: z.boolean(),
  logSeverities: z.array(LOG_SEVERITY_ENUM).min(1),
})

const SegmentedSetting = ({
  label,
  description,
  children,
}: {
  label: string
  description: string
  children: ReactNode
}) => (
  <div className="flex flex-col gap-2">
    <div className="flex flex-col gap-0.5">
      {sectionLabel(label)}
      {sectionDescription(description)}
    </div>
    {children}
  </div>
)

export interface IUserPreferencesPanel extends IPanel {
  theme: TThemePreference
  onThemeChange: (theme: TThemePreference) => void
  showIds: boolean
  onShowIdsChange: (showIds: boolean) => void
  isInstallsTabEnabled: boolean
  onInstallsTabChange: (isEnabled: boolean) => void
  isStatusBarEnabled: boolean
  onStatusBarChange: (isEnabled: boolean) => void
  tableVersion: TTableVersion
  onTableVersionChange: (version: TTableVersion) => void
  diffViewer: TDiffViewer
  onDiffViewerChange: (viewer: TDiffViewer) => void
  diffView: TDiffView
  onDiffViewChange: (view: TDiffView) => void
  diffWrap: TDiffWrap
  onDiffWrapChange: (wrap: TDiffWrap) => void
  planSections: TPlanSections
  onPlanSectionsChange: (sections: TPlanSections) => void
  logSort: TLogSort
  onLogSortChange: (sort: TLogSort) => void
  logView: TLogView
  onLogViewChange: (view: TLogView) => void
  logSystemLogs: boolean
  onLogSystemLogsChange: (include: boolean) => void
  logSeverities: TLogSeverity[]
  onLogSeveritiesChange: (severities: TLogSeverity[]) => void
  onResetPreferences: () => void
}

export const UserPreferencesPanel = ({
  theme,
  onThemeChange,
  showIds,
  onShowIdsChange,
  isInstallsTabEnabled,
  onInstallsTabChange,
  isStatusBarEnabled,
  onStatusBarChange,
  tableVersion,
  onTableVersionChange,
  diffViewer,
  onDiffViewerChange,
  diffView,
  onDiffViewChange,
  diffWrap,
  onDiffWrapChange,
  planSections,
  onPlanSectionsChange,
  logSort,
  onLogSortChange,
  logView,
  onLogViewChange,
  logSystemLogs,
  onLogSystemLogsChange,
  logSeverities,
  onLogSeveritiesChange,
  onResetPreferences,
  ...props
}: IUserPreferencesPanel) => {
  const values = {
    theme,
    showIds,
    installsTab: isInstallsTabEnabled,
    statusBar: isStatusBarEnabled,
    newTables: tableVersion === 'v2',
    newDiffViewer: diffViewer === 'v2',
    diffView,
    wrapLines: diffWrap === 'wrap',
    planSections,
    logSort,
    logView,
    logSystemLogs,
    logSeverities,
  }

  const form = useForm({
    defaultValues: values,
    validators: {
      onMount: preferencesSchema,
      onChange: preferencesSchema,
    },
  })

  const valuesKey = JSON.stringify(values)
  useEffect(() => {
    form.reset(values)
  }, [valuesKey])

  const appearance = (
    <div className="flex flex-col gap-6 pt-6">
      <form.Field
        name="theme"
        listeners={{
          onChange: ({ value }) => onThemeChange(value as TThemePreference),
        }}
      >
        {(field) => (
          <FormRadioGroup
            field={field}
            label={sectionLabel('Theme')}
            description={sectionDescription(
              'How the dashboard looks in this browser. Classic is the previous purple theme. Monochrome is black and white, with color kept for status.'
            )}
            optionsClassName="grid grid-cols-2 gap-x-4 gap-y-1"
            options={THEME_OPTIONS.map((option) => ({
              value: option.value,
              label: (
                <span className="inline-flex items-center gap-2">
                  <span
                    aria-hidden
                    className="inline-block size-5 shrink-0 rounded-full"
                    style={{
                      background: option.swatch,
                      boxShadow:
                        'inset 0 0 0 1px rgba(255, 255, 255, 0.22), 0 0 0 1px rgba(0, 0, 0, 0.35)',
                    }}
                  />
                  {option.label}
                </span>
              ),
            }))}
          />
        )}
      </form.Field>
    </div>
  )

  const display = (
    <div className="flex flex-col gap-6 pt-6">
      <form.Field
        name="showIds"
        listeners={{
          onChange: ({ value }) => onShowIdsChange(!!value),
        }}
      >
        {(field) => (
          <FormToggle
            field={field}
            label="Resource IDs"
            description="Show the raw ID under names on cards, tables and headers."
          />
        )}
      </form.Field>
      <form.Field
        name="installsTab"
        listeners={{
          onChange: ({ value }) => onInstallsTabChange(!!value),
        }}
      >
        {(field) => (
          <FormToggle
            field={field}
            label="Installs page"
            description="Show the org-level installs page in the main navigation."
          />
        )}
      </form.Field>
      <form.Field
        name="statusBar"
        listeners={{
          onChange: ({ value }) => onStatusBarChange(!!value),
        }}
      >
        {(field) => (
          <FormToggle
            field={field}
            label="Status bar"
            description="Show the status bar along the bottom of the dashboard."
          />
        )}
      </form.Field>
      <div className="flex flex-col gap-2">
        {sectionLabel('Logs')}
        {sectionDescription(
          'Defaults for logs. You can still change them wherever logs appear.'
        )}
      </div>
      <div className="flex flex-col gap-6 border-l pl-4 ml-3">
        <form.Field
          name="logSort"
          listeners={{
            onChange: ({ value }) => onLogSortChange(value as TLogSort),
          }}
        >
          {(field) => (
            <SegmentedSetting
              label="Order"
              description="Newest lines first, or oldest first."
            >
              <ToggleButton
                label="Log order"
                value={field.state.value as TLogSort}
                onChange={(value) => field.handleChange(value)}
                options={[
                  { value: 'desc', label: 'Latest first' },
                  { value: 'asc', label: 'Oldest first' },
                ]}
              />
            </SegmentedSetting>
          )}
        </form.Field>
        <form.Field
          name="logView"
          listeners={{
            onChange: ({ value }) => onLogViewChange(value as TLogView),
          }}
        >
          {(field) => (
            <SegmentedSetting
              label="View"
              description="Parsed log lines, or the raw stream."
            >
              <ToggleButton
                label="Log view"
                value={field.state.value as TLogView}
                onChange={(value) => field.handleChange(value)}
                options={[
                  { value: 'structured', label: 'Structured' },
                  { value: 'raw', label: 'Raw' },
                ]}
              />
            </SegmentedSetting>
          )}
        </form.Field>
        <form.Field
          name="logSystemLogs"
          listeners={{
            onChange: ({ value }) => onLogSystemLogsChange(!!value),
          }}
        >
          {(field) => (
            <FormToggle
              field={field}
              label="System logs"
              description="Include runner system logs with job output."
            />
          )}
        </form.Field>
        <form.Field
          name="logSeverities"
          listeners={{
            onChange: ({ value }) =>
              onLogSeveritiesChange(value as TLogSeverity[]),
          }}
        >
          {(field) => {
            const current = field.state.value as TLogSeverity[]
            const selected = new Set(current)

            return (
              <SegmentedSetting
                label="Levels"
                description="Which severities are selected by default. Trace and Debug are noisy."
              >
                <LogSeverityFilterList
                  selectedSeverities={selected}
                  onToggle={(severity) => {
                    if (selected.has(severity)) {
                      if (current.length <= 1) return
                      field.handleChange(
                        current.filter((item) => item !== severity)
                      )
                      return
                    }
                    field.handleChange([...current, severity])
                  }}
                  onOnly={(severity) => {
                    if (selected.size === 1 && selected.has(severity)) {
                      field.handleChange([...DEFAULT_LOG_SEVERITIES])
                      return
                    }
                    field.handleChange([severity])
                  }}
                />
              </SegmentedSetting>
            )
          }}
        </form.Field>
      </div>
    </div>
  )

  const beta = (
    <div className="flex flex-col gap-6 pt-6">
      {sectionDescription(
        'Early versions of new views. They may change, and you can switch back at any time.'
      )}
      <form.Field
        name="newTables"
        listeners={{
          onChange: ({ value }) => onTableVersionChange(value ? 'v2' : 'legacy'),
        }}
      >
        {(field) => (
          <FormToggle
            field={field}
            label="New tables"
            description="Choose columns and a card layout. Saved per table in this browser."
          />
        )}
      </form.Field>
      <form.Field
        name="newDiffViewer"
        listeners={{
          onChange: ({ value }) => onDiffViewerChange(value ? 'v2' : 'legacy'),
        }}
      >
        {(field) => (
          <FormToggle
            field={field}
            label="New plan diff viewer"
            description="Adds search, chunk collapsing and split view. Plan graphs stay in the current viewer."
          />
        )}
      </form.Field>
      {diffViewer === 'v2' ? (
        <div className="flex flex-col gap-6 border-l pl-4 ml-3">
          <form.Field
            name="diffView"
            listeners={{
              onChange: ({ value }) => onDiffViewChange(value as TDiffView),
            }}
          >
            {(field) => (
              <SegmentedSetting
                label="Plan diff view"
                description="Before and after in one column, or side by side."
              >
                <ToggleButton
                  label="Plan diff view"
                  value={field.state.value as TDiffView}
                  onChange={(value) => field.handleChange(value)}
                  options={[
                    { value: 'unified', label: 'Unified' },
                    { value: 'split', label: 'Split' },
                  ]}
                />
              </SegmentedSetting>
            )}
          </form.Field>
          <form.Field
            name="wrapLines"
            listeners={{
              onChange: ({ value }) =>
                onDiffWrapChange(value ? 'wrap' : 'scroll'),
            }}
          >
            {(field) => (
              <FormToggle
                field={field}
                label="Wrap long lines"
                description="Wrap lines to the available width instead of scrolling."
              />
            )}
          </form.Field>
          <form.Field
            name="planSections"
            listeners={{
              onChange: ({ value }) =>
                onPlanSectionsChange(value as TPlanSections),
            }}
          >
            {(field) => (
              <SegmentedSetting
                label="Plan sections"
                description="Whether sections start open when a plan loads."
              >
                <ToggleButton
                  label="Plan sections"
                  value={field.state.value as TPlanSections}
                  onChange={(value) => field.handleChange(value)}
                  options={[
                    { value: 'collapsed', label: 'Collapsed' },
                    { value: 'expanded', label: 'Expanded' },
                  ]}
                />
              </SegmentedSetting>
            )}
          </form.Field>
        </div>
      ) : null}
    </div>
  )

  return (
    <Panel
      heading="Preferences"
      footer={
        <Button type="button" variant="ghost" onClick={onResetPreferences}>
          Reset preferences
        </Button>
      }
      {...props}
    >
      <form
        autoComplete="off"
        noValidate
        onSubmit={(event) => event.preventDefault()}
      >
        <Tabs
          naturalHeight
          tabs={{ appearance, display, beta }}
          tabLabels={TABS}
        />
      </form>
    </Panel>
  )
}
