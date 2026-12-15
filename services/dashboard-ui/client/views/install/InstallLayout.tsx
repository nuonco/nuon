import { Outlet, useParams, useSearchParams, useLocation } from 'react-router'
import { LabelBadge } from '@/components/common/LabelBadge'
import { HeadingGroup } from '@/components/common/HeadingGroup'
import { ID } from '@/components/common/ID'
import { Icon } from '@/components/common/Icon'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { Time } from '@/components/common/Time'
import { Text } from '@/components/common/Text'
import { Button } from '@/components/common/Button'
import { EmptyState } from '@/components/common/EmptyState'
import { ErrorBoundary } from '@/components/common/ErrorBoundary'
import { PageSection } from '@/components/layout/PageSection'
import { InstallStatusesContainer } from '@/components/installs/InstallStatuses'
import { NewInstallHeader } from '@/components/installs/NewInstallHeader'
import { InstallBranchBanner } from '@/components/installs/InstallBranchBanner'
import { installAppBranchGroup } from '@/components/branches/active-app-branch-connection'
import { ChangeAppBranchButton } from '@/components/installs/management/ChangeAppBranch'
import { ChangeInstallGroupButton } from '@/components/installs/management/ChangeInstallGroup'
import {
  InstallSettingsPanel,
  useOpenInstallSettings,
  INSTALL_SETTINGS_PANEL_KEY,
} from '@/components/installs/InstallSettingsPanel'
import { AdminDashboardLink } from '@/components/admin/AdminDashboardLink'
import { PageLayout } from '@/components/layout/PageLayout'
import { PageContent } from '@/components/layout/PageContent'
import { PageHeader } from '@/components/layout/PageHeader'
import { SubNav } from '@/components/navigation/SubNav'
import { useInstallPage, useInstallRouteMatch } from '@/hooks/use-install-path'
import { usesReconcileHistory } from '@/lib/install-path'
import type { TNavItem } from '@/types'

import { PageSidebarProvider } from '@/providers/page-sidebar-provider'
import { InstallProvider } from '@/providers/install-provider'
import { InstallAppConfigProvider } from '@/providers/install-app-config-provider'
import { SurfacesProvider, hasPanelKey } from '@/providers/surfaces-provider'
import { ToastProvider } from '@/providers/toast-provider'

export const InstallLayout = () => {
  const params = useParams()

  return (
    <InstallProvider installId={params?.installId} shouldPoll>
      <InstallAppConfigProvider>
        <PageSidebarProvider>
          <ToastProvider>
            <SurfacesProvider>
              <InstallTemplate />
            </SurfacesProvider>
          </ToastProvider>
        </PageSidebarProvider>
      </InstallAppConfigProvider>
    </InstallProvider>
  )
}

const InstallContentError = () => (
  <PageSection>
    <EmptyState
      variant="diagram"
      emptyTitle="Something went wrong"
      emptyMessage="We couldn't load this page. Some of its data may be unavailable right now."
      action={
        <Button variant="secondary" onClick={() => window.location.reload()}>
          Try again
        </Button>
      }
    />
  </PageSection>
)

export const NEW_INSTALL_NAV_LINKS: TNavItem[] = [
  {
    path: `/`,
    iconVariant: 'HouseSimpleIcon',
    text: 'Overview',
  },
  {
    path: `/deployments`,
    iconVariant: 'ArrowsClockwiseIcon',
    text: 'Deployments',
  },
  {
    path: `/resources`,
    iconVariant: 'CardsIcon',
    text: 'Resources',
  },
  {
    path: `/health`,
    iconVariant: 'PulseIcon',
    text: 'Health',
  },
  {
    path: `/operations`,
    iconVariant: 'TerminalWindowIcon',
    text: 'Operations',
  },
  {
    path: `/configuration`,
    iconVariant: 'FadersIcon',
    text: 'Configuration',
  },
]

const RECONCILE_NAV_LINK: TNavItem = {
  path: `/reconcile`,
  iconVariant: 'GraphIcon',
  text: 'Reconcile',
}

const NEW_INSTALL_TAB_SECTIONS = [
  'resources',
  'reconcile',
  'operations',
  'configuration',
]

const InstallTemplate = () => {
  const {
    org,
    install,
    labelColors,
    refresh,
    href,
    nested: hasNewInstallIA,
  } = useInstallPage()
  const { pathname } = useLocation()
  const hasNotebooks = !!org?.features?.notebooks
  const installBasePath = href()
  const isTeardownWizard = !!useInstallRouteMatch('/teardown')
  const openSettings = useOpenInstallSettings()
  const [searchParams] = useSearchParams()
  const isSettingsOpen = hasPanelKey(searchParams, INSTALL_SETTINGS_PANEL_KEY)

  const navLinks: TNavItem[] = hasNewInstallIA
    ? usesReconcileHistory(org?.features, install.reconcile_mode)
      ? NEW_INSTALL_NAV_LINKS.map((link) =>
          'path' in link && link.path === '/deployments'
            ? RECONCILE_NAV_LINK
            : link
        )
      : NEW_INSTALL_NAV_LINKS
    : [
        { type: 'section', label: 'Overview' },
        {
          path: `/`,
          iconVariant: 'HouseSimpleIcon' as const,
          text: 'Overview',
        },
        {
          path: `/history`,
          iconVariant: 'TreeStructureIcon' as const,
          text: 'History',
        },
        {
          path: `/updates`,
          iconVariant: 'GitBranchIcon' as const,
          text: 'Updates',
        },
        {
          type: 'action',
          key: 'settings',
          iconVariant: 'GearIcon' as const,
          text: 'Settings',
          onClick: openSettings,
          isActive: isSettingsOpen,
        },
        { type: 'section', label: 'App' },
        {
          path: `/resources`,
          iconVariant: 'PulseIcon' as const,
          text: 'Resources',
        },
        {
          path: `/components`,
          iconVariant: 'CardsIcon' as const,
          text: 'Components',
        },
        {
          path: '/sandbox',
          iconVariant: 'ShippingContainerIcon' as const,
          text: 'Sandbox',
        },
        {
          path: `/roles`,
          iconVariant: 'FileLockIcon' as const,
          text: 'Roles',
        },
        {
          path: `/actions`,
          iconVariant: 'TerminalWindowIcon' as const,
          text: 'Actions',
        },
        {
          path: `/runbooks`,
          iconVariant: 'BookIcon' as const,
          text: 'Runbooks',
        },
        ...(hasNotebooks
          ? [
              {
                path: `/notebooks`,
                iconVariant: 'NotebookIcon' as const,
                text: 'Notebooks',
              },
            ]
          : []),
        { type: 'section', label: 'Customer' },
        {
          path: `/stacks`,
          iconVariant: 'StackIcon' as const,
          text: 'Stacks',
        },
        {
          path: `/policies`,
          iconVariant: 'ShieldCheckIcon' as const,
          text: 'Policy reports',
        },
        {
          path: `/inputs`,
          iconVariant: 'ListChecksIcon' as const,
          text: 'Current inputs',
        },
        {
          path: `/state`,
          iconVariant: 'CodeBlockIcon' as const,
          text: 'View state',
        },
        { type: 'section', label: 'Advanced' },
        {
          path: `/configs`,
          iconVariant: 'FadersIcon' as const,
          text: 'Configs',
        },
        {
          path: `/runner`,
          iconVariant: 'SneakerMoveIcon' as const,
          text: 'Install runner',
        },
      ]

  const sectionTabMatch = useInstallRouteMatch('/:section/:tab')
  const isNewIASectionTab =
    hasNewInstallIA &&
    NEW_INSTALL_TAB_SECTIONS.includes(sectionTabMatch?.params?.section ?? '')
  const isChildRoute =
    !!useInstallRouteMatch('/:section/:rest/*') && !isNewIASectionTab

  if (!install) return null
  if (isTeardownWizard) {
    return (
      <PageLayout>
        <Outlet />
      </PageLayout>
    )
  }

  const isManagedByConfig =
    install?.metadata?.managed_by === 'nuon/cli/install-config'

  return (
    <>
      <InstallSettingsPanel />
      <PageLayout
        className={hasNewInstallIA ? '[container-type:size]' : undefined}
      >
        {isChildRoute ? (
          <>
            <InstallBranchBanner className="px-4 md:px-6 py-3 border-t" />
            <PageContent className="border-t" variant="row">
              <SubNav
                basePath={installBasePath}
                links={navLinks}
                storageKey="subnav:install"
                sticky={hasNewInstallIA}
              />
              <div className="flex flex-col flex-1 min-w-0">
                <ErrorBoundary
                  key={pathname}
                  fallback={<InstallContentError />}
                >
                  <Outlet />
                </ErrorBoundary>
              </div>
            </PageContent>
          </>
        ) : (
          <>
            {hasNewInstallIA ? (
              <NewInstallHeader />
            ) : (
              <PageHeader>
                <div className="@container flex flex-col gap-6 w-full md:flex-row md:justify-between">
                  <HeadingGroup className="gap-1.5">
                    <div className="flex items-center gap-2 flex-wrap">
                      <Text variant="h3" weight="stronger" level={1}>
                        {install.name}
                      </Text>

                      {install.labels &&
                        Object.entries(install.labels).map(([key, value]) => (
                          <LabelBadge
                            key={key}
                            size="sm"
                            labelKey={key}
                            labelValue={value}
                            customColor={labelColors?.[key]}
                          />
                        ))}
                    </div>
                    <ID>{install.id}</ID>
                    <div className="flex items-center gap-3">
                      <Text variant="subtext" theme="info">
                        Last updated{' '}
                        <Time
                          variant="subtext"
                          time={install?.updated_at}
                          format="relative"
                        />
                      </Text>
                      <AdminDashboardLink
                        path={`/queues?owner_id=${install.id}`}
                        label="Admin panel"
                      />
                    </div>
                  </HeadingGroup>

                  <div className="flex items-start flex-wrap gap-4 md:gap-8">
                    {isManagedByConfig && (
                      <LabeledValue label="Managed by">
                        <Text variant="subtext">
                          <span className="flex items-center gap-1">
                            <Icon variant="FileCodeIcon" /> Install config
                          </span>
                        </Text>
                      </LabeledValue>
                    )}
                    <LabeledValue label="Branch">
                      <span className="flex items-center gap-2">
                        {install.app_branch ? (
                          <Link
                            href={`/${org?.id}/apps/${install?.app_id}/branches/${install.app_branch.id}`}
                          >
                            <span className="flex items-center gap-1">
                              <Icon variant="GitBranchIcon" size={14} />
                              {install.app_branch.name}
                            </span>
                          </Link>
                        ) : (
                          <Text variant="subtext" theme="neutral">
                            None
                          </Text>
                        )}
                        <ChangeAppBranchButton
                          compact
                          install={install}
                          onSuccess={refresh}
                        />
                      </span>
                    </LabeledValue>
                    {install.app_branch_id ? (
                      <LabeledValue label="Install group">
                        <span className="flex items-center gap-2">
                          <Text
                            variant="subtext"
                            family="mono"
                            theme={
                              installAppBranchGroup(install)
                                ? undefined
                                : 'neutral'
                            }
                          >
                            {installAppBranchGroup(install) || 'None'}
                          </Text>
                          <ChangeInstallGroupButton
                            compact
                            install={install}
                            onSuccess={refresh}
                          />
                        </span>
                      </LabeledValue>
                    ) : null}
                    <LabeledValue label="App">
                      <Link href={`/${org.id}/apps/${install.app_id}`}>
                        {install?.app?.name}
                      </Link>
                    </LabeledValue>
                    <InstallStatusesContainer collapsible />
                  </div>
                </div>
              </PageHeader>
            )}
            <InstallBranchBanner className="px-4 md:px-6 pb-4" />
            <PageContent className="border-t" variant="row">
              <SubNav
                basePath={installBasePath}
                links={navLinks}
                storageKey="subnav:install"
                sticky={hasNewInstallIA}
              />
              <div className="flex flex-col flex-1 min-w-0">
                <ErrorBoundary
                  key={pathname}
                  fallback={<InstallContentError />}
                >
                  <Outlet />
                </ErrorBoundary>
              </div>
            </PageContent>
          </>
        )}
      </PageLayout>
    </>
  )
}
