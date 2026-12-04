import { useQuery } from '@tanstack/react-query'
import { useOrg } from '@/hooks/use-org'
import { getAppStackTemplate } from '@/lib'
import type { TAPIError, TAppStackTemplate } from '@/types'

export const APP_STACK_TEMPLATE_QUERY_KEY = 'app-stack-template'

export const useAppStackTemplate = ({
  appId,
  configId,
}: {
  appId?: string
  configId?: string
}) => {
  const { org } = useOrg()

  return useQuery<TAppStackTemplate, TAPIError>({
    queryKey: [APP_STACK_TEMPLATE_QUERY_KEY, org?.id, appId, configId],
    queryFn: () =>
      getAppStackTemplate({
        orgId: org!.id,
        appId: appId!,
        configId: configId!,
      }),
    enabled: !!org?.id && !!appId && !!configId,
  })
}
