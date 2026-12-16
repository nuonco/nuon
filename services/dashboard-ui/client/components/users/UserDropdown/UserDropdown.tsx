import { AdminPanel } from '@/components/admin/AdminPanel'
import { Dropdown, type IDropdown } from '@/components/common/Dropdown'
import { Icon } from '@/components/common/Icon'
import { Link } from '@/components/common/Link'
import { Menu } from '@/components/common/Menu'
import { Text } from '@/components/common/Text'
import { OrgTelemetryButton } from '@/components/orgs/OrgTelemetry'
import { UserPreferencesPanel } from '../UserPreferencesPanel'
import { Toast } from '@/components/surfaces/Toast'
import { InviteUserButton } from '@/components/team/InviteUser'
import { cn } from '@/utils/classnames'
import { UserProfile } from '../UserProfile/UserProfile'
import { Button } from '@/components/common/Button'

export interface IUserDropdown
  extends Omit<IDropdown, 'buttonText' | 'children' | 'id' | 'variant'> {
  collapsible?: boolean
  isCollapsed?: boolean
  hideOrgSettings?: boolean
  isByoc: boolean
  isAdmin: boolean
  isNuonEmployee: boolean
  isDev: boolean
  apiUrl: string
  adminDashboardUrl?: string
  grafanaUiUrl?: string
  authServiceUrl: string
  notificationsSupported: boolean
  notificationPermission: string
  muted: boolean
  onToggleMute: () => void
  onRequestPermission: () => Promise<string>
  onAddPanel: (panel: React.ReactElement) => void
  onAddToast: (toast: React.ReactElement) => void
  user?: { name?: string; email?: string; picture?: string } | null
  isUserLoading: boolean
  onboardingFirstRun?: boolean
  onReopenOnboarding?: () => void
  onOpenTours?: () => void
}

export const UserDropdown = ({
  buttonClassName,
  collapsible,
  isCollapsed,
  hideOrgSettings,
  isByoc,
  isAdmin,
  isNuonEmployee,
  isDev,
  apiUrl,
  adminDashboardUrl,
  grafanaUiUrl,
  authServiceUrl,
  notificationsSupported,
  notificationPermission,
  muted,
  onToggleMute,
  onRequestPermission,
  onAddPanel,
  onAddToast,
  user,
  isUserLoading,
  onboardingFirstRun,
  onReopenOnboarding,
  onOpenTours,
  ...props
}: IUserDropdown) => {
  return (
    <Dropdown
      buttonClassName={cn('text-left !px-px !py-px', buttonClassName)}
      buttonText={
        <UserProfile
          collapsible={collapsible}
          isCollapsed={isCollapsed}
          isLoading={isUserLoading}
          user={user}
        />
      }
      id="profile"
      variant="ghost"
      {...props}
    >
      <Menu className="min-w-72">
        {!hideOrgSettings && (
          <Text variant="label" theme="neutral">
            Org settings
          </Text>
        )}
        {!hideOrgSettings && <InviteUserButton isMenuButton />}
        {!hideOrgSettings && <OrgTelemetryButton isMenuButton />}
        {!hideOrgSettings && onOpenTours && (
          <Button onClick={onOpenTours} isMenuButton>
            Product tours <Icon variant="SignpostIcon" />
          </Button>
        )}
        {!hideOrgSettings && (isByoc || !onboardingFirstRun) && (
          <Link href={isByoc ? '/byoc-setup' : '/onboarding'}>
            {isByoc ? 'Setup guide' : 'Re-open onboarding'}{' '}
            <Icon variant="SignpostIcon" />
          </Link>
        )}
        {!hideOrgSettings && !isByoc && onboardingFirstRun && (
          <Button onClick={onReopenOnboarding} isMenuButton>
            Re-open onboarding <Icon variant="SignpostIcon" />
          </Button>
        )}
        {!hideOrgSettings && <hr />}
        {!hideOrgSettings && isAdmin && (
          <Text variant="label" theme="neutral">
            Admin
          </Text>
        )}
        {!hideOrgSettings && (isNuonEmployee || isDev) && (
          <Button onClick={() => onAddPanel(<AdminPanel />)} isMenuButton>
            Admin controls <Icon variant="SlidersIcon" />
          </Button>
        )}
        {!hideOrgSettings && isAdmin && adminDashboardUrl && (
          <Link href="/admin/dashboard" isExternal>
            Admin dashboard
          </Link>
        )}
        {!hideOrgSettings && isAdmin && (
          <Link href="/admin/swagger" isExternal>
            Admin API
          </Link>
        )}
        {!hideOrgSettings && isAdmin && (
          <Link href="/admin/temporal" isExternal>
            Temporal dashboard
          </Link>
        )}
        {!hideOrgSettings && isAdmin && (
          <Link href="/admin/kafka" isExternal>
            Kafka UI
          </Link>
        )}
        {!hideOrgSettings && isAdmin && (
          <Link href="/public/swagger" isExternal>
            Public API
          </Link>
        )}
        {!hideOrgSettings && isAdmin && (
          <Link href={`${apiUrl}/httpbin`} isExternal>
            HTTPBin
          </Link>
        )}
        {!hideOrgSettings && isAdmin && <hr />}
        {grafanaUiUrl && (
          <Link href="/admin/grafana" isExternal>
            Grafana
          </Link>
        )}
        {!hideOrgSettings && (
          <Text variant="label" theme="neutral">
            User settings
          </Text>
        )}
        <Button
          onClick={() => onAddPanel(<UserPreferencesPanel />)}
          isMenuButton
        >
          Preferences <Icon variant="SlidersHorizontalIcon" />
        </Button>
        {notificationsSupported && notificationPermission === 'granted' ? (
          <Button
            onClick={() => {
              onToggleMute()
              onAddToast(
                <Toast
                  heading={
                    muted ? 'Notifications enabled' : 'Notifications disabled'
                  }
                >
                  <Text>
                    {muted
                      ? 'You will receive desktop notifications.'
                      : 'Desktop notifications are now muted.'}
                  </Text>
                </Toast>
              )
            }}
          >
            {muted ? 'Enable' : 'Disable'} notifications{' '}
            <Icon variant={muted ? 'BellIcon' : 'BellSlashIcon'} />
          </Button>
        ) : notificationsSupported && notificationPermission !== 'denied' ? (
          <Button
            onClick={async () => {
              const result = await onRequestPermission()
              if (result === 'granted') {
                onAddToast(
                  <Toast heading="Notifications enabled">
                    <Text>You will receive desktop notifications.</Text>
                  </Toast>
                )
              }
            }}
          >
            Enable notifications <Icon variant="BellIcon" />
          </Button>
        ) : null}
        <Link
          href={`${authServiceUrl}/logout`}
          className="!text-red-800 dark:!text-red-500"
          title="Sign out"
          isExternal
          target="_self"
        >
          Sign out <Icon variant="SignOutIcon" />
        </Link>
      </Menu>
    </Dropdown>
  )
}
