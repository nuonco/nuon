import { useDashboardPreferences } from '@/hooks/use-dashboard-preferences'
import { useSurfaces } from '@/hooks/use-surfaces'
import { useTheme } from '@/hooks/use-theme'
import { useTours } from '@/hooks/use-tours'
import type { IPanel } from '@/components/surfaces/Panel'
import { ToursPanel } from '@/components/tours/ToursPanel'
import { UserPreferencesPanel } from './UserPreferencesPanel'

export const UserPreferencesPanelContainer = ({
  onOpenTours,
  ...props
}: IPanel & { onOpenTours?: () => void }) => {
  const { preference, setPreference } = useTheme()
  const { isEnabled: isToursEnabled, tours } = useTours()
  const { addPanel } = useSurfaces()
  const openTours =
    onOpenTours ??
    (isToursEnabled && tours.length
      ? () => addPanel(<ToursPanel />)
      : undefined)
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
      onResetPreferences={() => {
        setPreference('system')
        resetPreferences()
      }}
      onOpenTours={openTours}
      {...props}
    />
  )
}
