import type { ComponentProps } from 'react'
import type { TAPIError } from '@/types'
import { JoinOrg } from './JoinOrg'

export default { title: 'Features / Orgs / Join org' }

const base: ComponentProps<typeof JoinOrg> = {
  email: 'alex@example.com',
  error: null,
  isLoading: false,
  loadFailed: false,
  offers: [
    {
      id: 'offer-acme',
      org_id: 'org-acme',
      org_name: 'Acme',
      roles: [
        {
          key: 'org_reader',
          title: 'Org Reader',
          description:
            'Read the org and its resources, with the existing Slack connection capability.',
        },
      ],
    },
  ],
  onJoin: () => {},
  onRetry: () => {},
  signOutUrl: '#',
}

export const Default = () => <JoinOrg {...base} />
export const Joining = () => <JoinOrg {...base} joiningOfferId="offer-acme" />
export const Loading = () => <JoinOrg {...base} isLoading offers={[]} />
export const LoadFailed = () => <JoinOrg {...base} loadFailed offers={[]} />
export const Unavailable = () => (
  <JoinOrg
    {...base}
    offers={[]}
    error={
      {
        error: 'signup_offer_unavailable',
        description:
          'This offer is no longer available. Ask an org admin for an invite.',
        user_error: true,
        status: 409,
      } as TAPIError
    }
  />
)
