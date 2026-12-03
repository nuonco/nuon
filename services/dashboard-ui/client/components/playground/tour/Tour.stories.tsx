export default {
  title: 'Playground / Tours',
  fullBleed: true,
}

import type { ReactNode } from 'react'
import { BreadcrumbContext } from '@/providers/breadcrumb-provider'
import { NotificationContext } from '@/providers/notification-provider'
import { SidebarContext } from '@/providers/sidebar-provider'
import { DashboardLandingPage } from '../dashboard/DashboardLandingPage'
import {
  dashboardLandingAnnouncements,
  dashboardLandingRuns,
} from '../dashboard/DashboardLandingPage.fixtures'
import { BranchDeploymentOverview } from '../branch-deployment/BranchDeploymentOverview'
import { awaitingApprovalOverview } from '../branch-deployment/fixtures'
import { TourAnchorMap } from './TourAnchorMap'
import { TourApp } from './TourApp'
import { TourDemo } from './TourDemo'
import { TourEditor } from './TourEditor'
import { TOUR_ROLES, type TTourRole } from './tour-schema'
import { tourById } from './tours'

const dashboardIntro = tourById('dashboard-intro')
const appBranches = tourById('app-branches')

const mockBreadcrumb = {
  breadcrumbLinks: [{ path: '/org-1', text: 'Acme' }],
  isLoading: false,
  updateBreadcrumb: () => {},
}

const mockSidebar = {
  isSidebarOpen: true,
  closeSidebar: () => {},
  openSidebar: () => {},
  toggleSidebar: () => {},
}

const mockNotifications = {
  emitNotification: async () => false,
  permission: 'default' as NotificationPermission,
  requestPermission: async () => 'default' as NotificationPermission,
  isSupported: false,
  settings: { permissionRequested: false },
  hasRequestedPermission: false,
  muted: false,
  toggleMute: () => {},
}

const Providers = ({ children }: { children: ReactNode }) => (
  <NotificationContext.Provider value={mockNotifications}>
    <BreadcrumbContext.Provider value={mockBreadcrumb}>
      <SidebarContext.Provider value={mockSidebar}>
        {children}
      </SidebarContext.Provider>
    </BreadcrumbContext.Provider>
  </NotificationContext.Provider>
)

const MockDashboard = () => (
  <div className="flex h-full min-h-0">
    <DashboardLandingPage
      orgName="Acme"
      runs={dashboardLandingRuns}
      announcements={dashboardLandingAnnouncements}
    />
  </div>
)

type TTourStoryArgs = { role: TTourRole }

const roleArgTypes = {
  role: {
    options: TOUR_ROLES,
    control: { type: 'select' as const },
    defaultValue: 'org_admin',
  },
}

export const Dashboard = ({ role = 'org_admin' }: TTourStoryArgs) => (
  <Providers>
    <TourDemo tour={dashboardIntro} role={role}>
      <MockDashboard />
    </TourDemo>
  </Providers>
)
Dashboard.argTypes = roleArgTypes

const MockBranch = () => (
  <div className="h-full overflow-y-auto">
    <BranchDeploymentOverview overview={awaitingApprovalOverview} />
  </div>
)

export const AppBranches = ({ role = 'org_admin' }: TTourStoryArgs) => (
  <Providers>
    <TourDemo tour={appBranches} role={role}>
      <MockBranch />
    </TourDemo>
  </Providers>
)
AppBranches.storyName = 'App branches'
AppBranches.argTypes = roleArgTypes

export const Launcher = ({ role = 'org_admin' }: TTourStoryArgs) => (
  <Providers>
    <TourApp
      role={role}
      pages={{ dashboard: <MockDashboard />, branches: <MockBranch /> }}
    />
  </Providers>
)
Launcher.storyName = 'Tour launcher'
Launcher.argTypes = roleArgTypes

export const Editor = ({ role = 'org_admin' }: TTourStoryArgs) => (
  <Providers>
    <TourEditor initialTour={dashboardIntro} role={role}>
      <MockDashboard />
    </TourEditor>
  </Providers>
)
Editor.storyName = 'JSON editor'
Editor.argTypes = roleArgTypes

export const Anchors = () => (
  <Providers>
    <TourAnchorMap>
      <MockDashboard />
    </TourAnchorMap>
  </Providers>
)
Anchors.storyName = 'Anchor map'
