import { InstallReconcile } from '@/components/install-reconcile/InstallReconcile'
import { PageSection } from '@/components/layout/PageSection'
import { SectionHeader } from '@/components/layout/SectionHeader'
import { Breadcrumbs } from '@/components/navigation/Breadcrumb'
import { PageTitle } from '@/components/navigation/PageTitle'
import { useInstall } from '@/hooks/use-install'
import { useOrg } from '@/hooks/use-org'
import { NotFound } from '@/views/NotFound'

export const NewInstallReconcile = () => {
  const { org } = useOrg()
  const { install } = useInstall()
  const path = `/${org?.id}/installs/${install?.id}/reconcile`

  if (!org) return null
  if (!org.features?.reconcile) return <NotFound />

  return (
    <PageSection>
      <PageTitle segments={['Reconcile', install?.name]} />
      <Breadcrumbs
        breadcrumbs={[
          { path: `/${org.id}`, text: org.name },
          { path: `/${org.id}/installs`, text: 'Installs' },
          { path: `/${org.id}/installs/${install?.id}`, text: install?.name },
          { path, text: 'Reconcile' },
        ]}
      />
      <SectionHeader
        title="Reconcile"
        description="Live state of each resource, and deployments that bring drifted resources back in line with the install's desired configuration."
      />
      <InstallReconcile />
    </PageSection>
  )
}
