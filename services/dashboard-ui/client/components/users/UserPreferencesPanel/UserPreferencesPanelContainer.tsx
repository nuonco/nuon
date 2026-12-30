import { useDashboardPreferences } from '@/hooks/use-dashboard-preferences'
import { useTheme } from '@/hooks/use-theme'
import type { IPanel } from '@/components/surfaces/Panel'
import { UserPreferencesPanel } from './UserPreferencesPanel'

export const UserPreferencesPanelContainer = (props: IPanel) => {
  const { preference, setPreference } = useTheme()
  const {
    showIds,
    setShowIds,
    isInstallsTabEnabled,
    setIsInstallsTabEnabled,
    isStatusBarEnabled,
    setIsStatusBarEnabled,
    tableVersion,
    setTableVersion,
    diffViewer,
    setDiffViewer,
    diffView,
    setDiffView,
    diffWrap,
    setDiffWrap,
    planSections,
    setPlanSections,
    logSort,
    setLogSort,
    logView,
    setLogView,
    logSystemLogs,
    setLogSystemLogs,
    logSeverities,
    setLogSeverities,
    resetPreferences,
  } = useDashboardPreferences()

  return (
    <UserPreferencesPanel
      theme={preference}
      onThemeChange={setPreference}
      showIds={showIds}
      onShowIdsChange={setShowIds}
      isInstallsTabEnabled={isInstallsTabEnabled}
      onInstallsTabChange={setIsInstallsTabEnabled}
      isStatusBarEnabled={isStatusBarEnabled}
      onStatusBarChange={setIsStatusBarEnabled}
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
        setPreference('system')
        resetPreferences()
      }}
      {...props}
    />
  )
}
