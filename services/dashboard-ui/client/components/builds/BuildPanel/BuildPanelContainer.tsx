import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useOrg } from '@/hooks/use-org'
import { getComponent } from '@/lib'
import { BuildPanel, type IBuildPanel } from './BuildPanel'

export const BuildPanelContainer = ({
  buildId,
  componentId,
  title,
  ...panelProps
}: Omit<IBuildPanel, 'component'>) => {
  const { org } = useOrg()
  const { data: component } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['component', org?.id, componentId],
    queryFn: () => getComponent({ orgId: org.id, componentId }),
    enabled: !!org?.id && !!componentId,
  })

  return (
    <BuildPanel
      buildId={buildId}
      componentId={componentId}
      component={component}
      title={title}
      {...panelProps}
    />
  )
}
