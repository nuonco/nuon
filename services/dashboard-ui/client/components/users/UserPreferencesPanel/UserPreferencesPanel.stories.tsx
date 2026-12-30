export default {
  title: 'Features / Users / Preferences panel',
}

import { useState } from 'react'
import { UserPreferencesPanel } from './UserPreferencesPanel'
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

const Demo = ({
  initialViewer = 'legacy',
  initialTableVersion = 'legacy',
}: {
  initialViewer?: TDiffViewer
  initialTableVersion?: TTableVersion
}) => {
  const [theme, setTheme] = useState<TThemePreference>('system')
  const [showIds, setShowIds] = useState(false)
  const [installsTab, setInstallsTab] = useState(false)
  const [statusBar, setStatusBar] = useState(true)
  const [tableVersion, setTableVersion] =
    useState<TTableVersion>(initialTableVersion)
  const [diffViewer, setDiffViewer] = useState<TDiffViewer>(initialViewer)
  const [diffView, setDiffView] = useState<TDiffView>('unified')
  const [diffWrap, setDiffWrap] = useState<TDiffWrap>('scroll')
  const [planSections, setPlanSections] = useState<TPlanSections>('collapsed')
  const [logSort, setLogSort] = useState<TLogSort>('desc')
  const [logView, setLogView] = useState<TLogView>('structured')
  const [logSystemLogs, setLogSystemLogs] = useState(true)
  const [logSeverities, setLogSeverities] = useState<TLogSeverity[]>([
    ...DEFAULT_LOG_SEVERITIES,
  ])

  return (
    <UserPreferencesPanel
      isVisible
      panelId="preferences-story"
      theme={theme}
      onThemeChange={setTheme}
      showIds={showIds}
      onShowIdsChange={setShowIds}
      isInstallsTabEnabled={installsTab}
      onInstallsTabChange={setInstallsTab}
      isStatusBarEnabled={statusBar}
      onStatusBarChange={setStatusBar}
      tableVersion={tableVersion}
      onTableVersionChange={setTableVersion}
      diffViewer={diffViewer}
      onDiffViewerChange={setDiffViewer}
      diffView={diffView}
      onDiffViewChange={setDiffView}
      diffWrap={diffWrap}
      onDiffWrapChange={setDiffWrap}
      planSections={planSections}
      onPlanSectionsChange={setPlanSections}
      logSort={logSort}
      onLogSortChange={setLogSort}
      logView={logView}
      onLogViewChange={setLogView}
      logSystemLogs={logSystemLogs}
      onLogSystemLogsChange={setLogSystemLogs}
      logSeverities={logSeverities}
      onLogSeveritiesChange={setLogSeverities}
      onResetPreferences={() => {
        setTheme('system')
        setShowIds(false)
        setInstallsTab(false)
        setStatusBar(true)
        setTableVersion('legacy')
        setDiffViewer('legacy')
        setDiffView('unified')
        setDiffWrap('scroll')
        setPlanSections('collapsed')
        setLogSort('desc')
        setLogView('structured')
        setLogSystemLogs(true)
        setLogSeverities([...DEFAULT_LOG_SEVERITIES])
      }}
    />
  )
}

export const Default = () => <Demo />

export const NewDiffViewerSelected = () => <Demo initialViewer="v2" />

export const NewTablesSelected = () => <Demo initialTableVersion="v2" />
