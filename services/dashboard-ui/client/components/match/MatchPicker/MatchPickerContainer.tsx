import { useMemo } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useOrg } from '@/hooks/use-org'
import { getApps } from '@/lib'
import type { SubscriptionMatch } from '../types'
import { MatchPicker } from './MatchPicker'

export const MatchPickerContainer = ({
  value,
  onChange,
  disabled,
}: {
  value: SubscriptionMatch | undefined
  onChange: (next: SubscriptionMatch | undefined) => void
  disabled?: boolean
}) => {
  const { org } = useOrg()

  const appsQuery = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['match-picker-apps', org.id],
    queryFn: () => getApps({ orgId: org.id, limit: 100 }),
    enabled: !!org?.id,
  })

  const appOptions = useMemo(
    () =>
      (appsQuery.data?.data ?? []).map((a) => ({
        value: a.id ?? '',
        label: a.name ?? a.id ?? '',
      })),
    [appsQuery.data]
  )

  return (
    <MatchPicker
      value={value}
      onChange={onChange}
      disabled={disabled}
      appOptions={appOptions}
      appsLoading={appsQuery.isLoading}
    />
  )
}
