import { useParams } from 'react-router'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { LabelBadge } from '@/components/common/LabelBadge'
import { useApp } from '@/hooks/use-app'
import { useOrg } from '@/hooks/use-org'
import { getAction } from '@/lib'
import { AppActionDetail } from './AppActionDetail'

export const AppActionDetailContainer = () => {
  const { actionId, branchId } = useParams()
  const { org } = useOrg()
  const { app, labelColors } = useApp()
  const appBase = branchId
    ? `/${org?.id}/apps/${app?.id}/branches/${branchId}`
    : `/${org?.id}/apps/${app?.id}`

  const { data: action, isLoading } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['action', org?.id, app?.id, actionId],
    queryFn: () =>
      getAction({ orgId: org.id, appId: app.id, actionId: actionId! }),
    enabled: !!org?.id && !!app?.id && !!actionId,
  })

  const config = action?.configs?.[0]
  const labelKeys = Object.keys(action?.labels ?? {}).sort()

  return (
    <AppActionDetail
      isLoading={isLoading}
      title={action?.name}
      actionId={actionId}
      identity={
        labelKeys.length ? (
          <span className="flex flex-wrap gap-1">
            {labelKeys.map((k) => (
              <LabelBadge
                key={k}
                labelKey={k}
                labelValue={action?.labels?.[k]}
                size="sm"
                customColor={labelColors?.[k]}
              />
            ))}
          </span>
        ) : null
      }
      config={config}
      componentPath={(componentId) =>
        `${appBase}/components/${componentId}`
      }
      steps={config?.steps}
    />
  )
}
