import { createContext, useMemo, useState } from 'react'
import { useAuth } from '@/hooks/use-auth'
import { useConfig } from '@/hooks/use-config'
import { useStoredViewMode } from '@/hooks/use-stored-view-mode'
import {
  getInstallsTabEnabled,
  getStatusBarEnabled,
  setInstallsTabEnabled,
  setStatusBarEnabled,
} from '@/lib/cookies'

export type TDiffViewer = 'legacy' | 'v2'
export type TDiffWrap = 'scroll' | 'wrap'
export type TDiffView = 'unified' | 'split'
export type TPlanSections = 'collapsed' | 'expanded'
export type TTableVersion = 'legacy' | 'v2'
export type TLogSort = 'asc' | 'desc'

export const DIFF_VIEWERS: readonly TDiffViewer[] = ['legacy', 'v2']
export const DIFF_WRAPS: readonly TDiffWrap[] = ['scroll', 'wrap']
export const DIFF_VIEWS: readonly TDiffView[] = ['unified', 'split']
export const PLAN_SECTIONS: readonly TPlanSections[] = [
  'collapsed',
  'expanded',
]

export const TABLE_VERSIONS: readonly TTableVersion[] = ['legacy', 'v2']
export const LOG_SORTS: readonly TLogSort[] = ['asc', 'desc']

export const SHOW_IDS_STORAGE_KEY = 'nuon-show-ids'

export const DEFAULT_DIFF_VIEWER: TDiffViewer = 'legacy'
export const DEFAULT_DIFF_WRAP: TDiffWrap = 'scroll'
export const DEFAULT_DIFF_VIEW: TDiffView = 'unified'
export const DEFAULT_PLAN_SECTIONS: TPlanSections = 'collapsed'
export const DEFAULT_TABLE_VERSION: TTableVersion = 'legacy'
export const DEFAULT_LOG_SORT: TLogSort = 'desc'

function readStoredShowIds(): boolean | undefined {
  try {
    const stored = localStorage.getItem(SHOW_IDS_STORAGE_KEY)
    if (stored === 'shown') return true
    if (stored === 'hidden') return false
  } catch {}
  return undefined
}

function writeStoredShowIds(showIds: boolean | undefined) {
  try {
    if (showIds === undefined) localStorage.removeItem(SHOW_IDS_STORAGE_KEY)
    else localStorage.setItem(SHOW_IDS_STORAGE_KEY, showIds ? 'shown' : 'hidden')
  } catch {}
}

export interface IDashboardPreferencesContext {
  showIds: boolean
  setShowIds: (showIds: boolean) => void
  isStatusBarEnabled: boolean
  setIsStatusBarEnabled: (isEnabled: boolean) => void
  isInstallsTabEnabled: boolean
  setIsInstallsTabEnabled: (isEnabled: boolean) => void
  diffViewer: TDiffViewer
  setDiffViewer: (viewer: TDiffViewer) => void
  diffWrap: TDiffWrap
  setDiffWrap: (wrap: TDiffWrap) => void
  diffView: TDiffView
  setDiffView: (view: TDiffView) => void
  planSections: TPlanSections
  setPlanSections: (sections: TPlanSections) => void
  tableVersion: TTableVersion
  setTableVersion: (version: TTableVersion) => void
  logSort: TLogSort
  setLogSort: (sort: TLogSort) => void
  resetPreferences: () => void
}

export const DashboardPreferencesContext = createContext<
  IDashboardPreferencesContext | undefined
>(undefined)

export const DashboardPreferencesProvider = ({
  children,
}: {
  children: React.ReactNode
}) => {
  const { installsTabAutoEnabled, statusBarAutoEnabled } = useConfig()
  const { isNuonEmployee } = useAuth()
  const [storedShowIds, setStoredShowIds] = useState(readStoredShowIds)
  const showIds = storedShowIds ?? isNuonEmployee
  const [isStatusBarEnabled, setIsStatusBarEnabledState] = useState(
    () => getStatusBarEnabled() ?? statusBarAutoEnabled ?? true
  )
  const [isInstallsTabEnabled, setIsInstallsTabEnabledState] = useState(
    () => getInstallsTabEnabled() ?? installsTabAutoEnabled ?? false
  )
  const [diffViewer, setDiffViewer] = useStoredViewMode<TDiffViewer>(
    'nuon-diff-viewer',
    DIFF_VIEWERS,
    DEFAULT_DIFF_VIEWER
  )
  const [diffWrap, setDiffWrap] = useStoredViewMode<TDiffWrap>(
    'nuon-diff-wrap',
    DIFF_WRAPS,
    DEFAULT_DIFF_WRAP
  )
  const [diffView, setDiffView] = useStoredViewMode<TDiffView>(
    'nuon-diff-view',
    DIFF_VIEWS,
    DEFAULT_DIFF_VIEW
  )
  const [planSections, setPlanSections] = useStoredViewMode<TPlanSections>(
    'nuon-plan-sections',
    PLAN_SECTIONS,
    DEFAULT_PLAN_SECTIONS
  )
  const [tableVersion, setTableVersion] = useStoredViewMode<TTableVersion>(
    'nuon-table-version',
    TABLE_VERSIONS,
    DEFAULT_TABLE_VERSION
  )
  const [logSort, setLogSort] = useStoredViewMode<TLogSort>(
    'nuon-log-sort',
    LOG_SORTS,
    DEFAULT_LOG_SORT
  )

  const value = useMemo(
    () => ({
      showIds,
      setShowIds: (next: boolean) => {
        writeStoredShowIds(next)
        setStoredShowIds(next)
      },
      isStatusBarEnabled,
      setIsStatusBarEnabled: (isEnabled: boolean) => {
        setStatusBarEnabled(isEnabled)
        setIsStatusBarEnabledState(isEnabled)
      },
      isInstallsTabEnabled,
      setIsInstallsTabEnabled: (isEnabled: boolean) => {
        setInstallsTabEnabled(isEnabled)
        setIsInstallsTabEnabledState(isEnabled)
      },
      diffViewer,
      setDiffViewer,
      diffWrap,
      setDiffWrap,
      diffView,
      setDiffView,
      planSections,
      setPlanSections,
      tableVersion,
      setTableVersion,
      logSort,
      setLogSort,
      resetPreferences: () => {
        writeStoredShowIds(undefined)
        setStoredShowIds(undefined)
        const statusBarDefault = statusBarAutoEnabled ?? true
        const installsTabDefault = installsTabAutoEnabled ?? false
        setStatusBarEnabled(statusBarDefault)
        setIsStatusBarEnabledState(statusBarDefault)
        setInstallsTabEnabled(installsTabDefault)
        setIsInstallsTabEnabledState(installsTabDefault)
        setDiffViewer(DEFAULT_DIFF_VIEWER)
        setDiffWrap(DEFAULT_DIFF_WRAP)
        setDiffView(DEFAULT_DIFF_VIEW)
        setPlanSections(DEFAULT_PLAN_SECTIONS)
        setTableVersion(DEFAULT_TABLE_VERSION)
        setLogSort(DEFAULT_LOG_SORT)
      },
    }),
    [
      showIds,
      installsTabAutoEnabled,
      statusBarAutoEnabled,
      isInstallsTabEnabled,
      isStatusBarEnabled,
      diffViewer,
      setDiffViewer,
      diffWrap,
      setDiffWrap,
      diffView,
      setDiffView,
      planSections,
      setPlanSections,
      tableVersion,
      setTableVersion,
      logSort,
      setLogSort,
    ]
  )

  return (
    <DashboardPreferencesContext.Provider value={value}>
      {children}
    </DashboardPreferencesContext.Provider>
  )
}
