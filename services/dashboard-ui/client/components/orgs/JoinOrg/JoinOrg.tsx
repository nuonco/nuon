import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Card } from '@/components/common/Card'
import { Icon } from '@/components/common/Icon'
import { Link } from '@/components/common/Link'
import { Loading } from '@/components/common/Loading'
import { Logo } from '@/components/common/Logo'
import { Text } from '@/components/common/Text'
import { OrgAvatar } from '@/components/orgs/OrgAvatar'
import type { TAPIError, TSignupOffer } from '@/types'

interface IJoinOrg {
  email?: string
  error: TAPIError | null
  isLoading: boolean
  joiningOfferId?: string
  loadFailed: boolean
  offers: TSignupOffer[]
  onJoin: (offer: TSignupOffer) => void
  onRetry: () => void
  signOutUrl: string
}

export const JoinOrg = ({
  email,
  error,
  isLoading,
  joiningOfferId,
  loadFailed,
  offers,
  onJoin,
  onRetry,
  signOutUrl,
}: IJoinOrg) => (
  <main className="flex min-h-screen flex-col items-center justify-center gap-8 bg-background p-6">
    <Logo />
    <div className="flex w-full max-w-md flex-col gap-6">
      <div className="flex flex-col items-center gap-2 text-center">
        <Text variant="h2" role="heading" level={1}>
          Join your organization
        </Text>
        {email ? (
          <Text variant="body" theme="neutral">
            Signed in as {email}
          </Text>
        ) : null}
      </div>

      {error ? (
        <Banner theme="error">
          <span className="flex flex-col gap-1">
            <Text>Unable to join the organization</Text>
            <Text variant="subtext">
              {error.description || 'This is usually temporary. Try again.'}
            </Text>
          </span>
        </Banner>
      ) : null}

      {isLoading ? <Loading variant="large" /> : null}

      {loadFailed ? (
        <Card className="items-center text-center">
          <Text variant="body">Unable to load your organization</Text>
          <Button onClick={onRetry}>Try again</Button>
        </Card>
      ) : null}

      {offers.map((offer) => (
        <Card key={offer.id}>
          <div className="flex items-center gap-4">
            <OrgAvatar name={offer.org_name} size="lg" />
            <Text variant="h3" className="min-w-0 break-words">
              {offer.org_name}
            </Text>
          </div>
          {offer.roles?.map((role) => (
            <div key={role.key} className="flex flex-col gap-1">
              <Text variant="body" weight="strong">
                You will join as {role.title}
              </Text>
              <Text variant="subtext" theme="neutral">
                {role.description}
              </Text>
            </div>
          ))}
          <Button
            variant="primary"
            className="w-full justify-center"
            disabled={!!joiningOfferId}
            onClick={() => onJoin(offer)}
          >
            {joiningOfferId === offer.id ? (
              <span className="flex items-center gap-2">
                <Icon variant="Loading" /> Joining
              </span>
            ) : (
              `Join ${offer.org_name}`
            )}
          </Button>
        </Card>
      ))}
    </div>
    <Link href={signOutUrl} isExternal target="_self">
      Sign out
    </Link>
  </main>
)
