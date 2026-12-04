import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Outlet } from 'react-router'
import { MainLayout } from '@/components/layout/MainLayout'
import { OrgStatusBar } from '@/components/orgs/OrgStatusBar'
import { getSidebarOpen } from '@/lib/cookies'
import { getAPIVersion } from '@/lib'
import { APIHealthProvider } from '@/providers/api-health-provider'
import { BreadcrumbProvider } from '@/providers/breadcrumb-provider'
import { NotificationProvider } from '@/providers/notification-provider'
import { InstallRoutingProvider } from '@/hooks/use-install-path'
import { OrgProvider } from '@/providers/org-provider'
import { OrgStatusSSEProvider } from '@/providers/org-status-sse-provider'
import { ActiveWorkflowsProvider } from '@/providers/active-workflows-provider'
import { WorkflowApprovalsProvider } from '@/providers/workflow-approvals-provider'
import { SidebarProvider } from '@/providers/sidebar-provider'
import { SurfacesProvider } from '@/providers/surfaces-provider'
import { ToastProvider } from '@/providers/toast-provider'
import { useSpotlight } from '@/hooks/use-spotlight'
import { useHelp } from '@/hooks/use-help'
import { useNavShortcuts } from '@/hooks/use-nav-shortcuts'
import { useDashboardPreferences } from '@/hooks/use-dashboard-preferences'
import { VCSConnectionSuccess } from '@/components/vcs-connections/VCSConnectionSuccess'
import { DashboardPreferencesProvider } from '@/providers/dashboard-preferences-provider'
import { TourProvider } from '@/providers/tour-provider'

const SpotlightListener = () => {
  useSpotlight()
  useHelp()
  useNavShortcuts()
  return null
}

const PreferredOrgStatusBar = () => {
  const { isStatusBarEnabled } = useDashboardPreferences()
  return isStatusBarEnabled ? <OrgStatusBar /> : null
}

export const OrgLayout = () => {
  const { data: versions } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['version'],
    queryFn: getAPIVersion,
  })

  return (
    <NotificationProvider autoRequestOnLoad={true} autoRequestDelay={3000}>
      <APIHealthProvider shouldPoll>
        <OrgProvider>
          <InstallRoutingProvider>
            <BreadcrumbProvider>
              <SidebarProvider initIsSidebarOpen={getSidebarOpen()}>
                <ToastProvider>
                  <OrgStatusSSEProvider>
                    <ActiveWorkflowsProvider>
                      <WorkflowApprovalsProvider>
                        <DashboardPreferencesProvider>
                          <TourProvider>
                            <SurfacesProvider>
                              <SpotlightListener />
                              <VCSConnectionSuccess />
                              <MainLayout
                                versions={{
                                  api: {
                                    git_ref: versions?.api?.git_ref ?? '',
                                    version: versions?.api?.version ?? '',
                                  },
                                  ui: {
                                    version: versions?.ui?.version ?? '',
                                  },
                                }}
                              >
                                <Outlet />
                                <PreferredOrgStatusBar />
                              </MainLayout>
                            </SurfacesProvider>
                          </TourProvider>
                        </DashboardPreferencesProvider>
                      </WorkflowApprovalsProvider>
                    </ActiveWorkflowsProvider>
                  </OrgStatusSSEProvider>
                </ToastProvider>
              </SidebarProvider>
            </BreadcrumbProvider>
          </InstallRoutingProvider>
        </OrgProvider>
      </APIHealthProvider>
    </NotificationProvider>
  )
}
