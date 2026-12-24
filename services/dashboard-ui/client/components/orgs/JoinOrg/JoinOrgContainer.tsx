import { useEffect } from 'react'
import { useSearchParams } from 'react-router'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useAuth } from '@/hooks/use-auth'
import { useConfig } from '@/hooks/use-config'
import { acceptSignupOffer, getSignupOffers } from '@/lib'
import { setOrgSession } from '@/lib/cookies'
import type { TAPIError, TSignupOffer } from '@/types'
import { joinDestination } from './join-destination'
import { JoinOrg as JoinOrgPresentation } from './JoinOrg'

export const JoinOrg = () => {
  const { appUrl, authServiceUrl } = useConfig()
  const { user } = useAuth()
  const [params] = useSearchParams()

  const {
    data: offers,
    isError,
    isLoading,
    refetch,
  } = useQuery({
    queryKey: ['signup-offers'],
    queryFn: getSignupOffers,
    retry: false,
  })

  const { mutate, isPending, isSuccess, variables, error } = useMutation<
    unknown,
    TAPIError,
    TSignupOffer
  >({
    mutationFn: (offer) => acceptSignupOffer({ offerId: offer.id! }),
    onSuccess: (_, offer) => {
      setOrgSession(offer.org_id!)
      window.location.assign(
        joinDestination({
          orgId: offer.org_id!,
          returnUrl: params.get('url'),
          trustedUrls: [appUrl, authServiceUrl],
        })
      )
    },
  })

  const nothingToJoin = offers?.length === 0 && !isPending && !isSuccess
  useEffect(() => {
    if (nothingToJoin) window.location.replace('/')
  }, [nothingToJoin])

  return (
    <JoinOrgPresentation
      email={user?.email}
      error={error}
      isLoading={isLoading || nothingToJoin}
      joiningOfferId={isPending || isSuccess ? variables?.id : undefined}
      loadFailed={isError}
      offers={error?.status === 409 ? [] : (offers ?? [])}
      onJoin={mutate}
      onRetry={() => void refetch()}
      signOutUrl={`${authServiceUrl ?? ''}/logout`}
    />
  )
}
