import { useParams } from 'react-router'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ComponentDetail as ComponentDetailContent } from '@/components/components/ComponentDetail'
import { Breadcrumbs } from '@/components/navigation/Breadcrumb'
import { PageTitle } from '@/components/navigation/PageTitle'
import { useApp } from '@/hooks/use-app'
import { useOptionalBranch } from '@/hooks/use-branch'
import { useOrg } from '@/hooks/use-org'
import { getComponent } from '@/lib'

export const ComponentDetail = () => {
  const { componentId, branchId } = useParams()
  const { org } = useOrg()
  const { app } = useApp()
  const branch = useOptionalBranch()?.branch

  const { data: component } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['component', org?.id, app?.id, componentId],
    queryFn: () => getComponent({ orgId: org.id, componentId: componentId! }),
    enabled: !!org?.id && !!app?.id && !!componentId,
  })

  const appBase = branchId
    ? `/${org?.id}/apps/${app?.id}/branches/${branchId}`
    : `/${org?.id}/apps/${app?.id}`
  const componentBasePath = `${appBase}/components/${componentId}`

  return (
    <>
      <PageTitle segments={[component?.name ?? 'Component', app?.name]} />
      <Breadcrumbs
        breadcrumbs={[
          { path: `/${org?.id}`, text: org?.name },
          { path: `/${org?.id}/apps`, text: 'Apps' },
          { path: `/${org?.id}/apps/${app?.id}`, text: app?.name },
          ...(branchId && branch?.name
            ? [{ path: appBase, text: branch.name }]
            : []),
          {
            path: `${appBase}/components`,
            text: 'Components',
          },
          {
            path: componentBasePath,
            text: component?.name,
          },
        ]}
      />
      <ComponentDetailContent />
    </>
  )
}
