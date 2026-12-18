import { PageTitle } from '@/components/navigation/PageTitle'
import {
  InstallReconcile,
  ReconcileHistory,
} from '@/components/install-reconcile/InstallReconcile'
import { useInstallPage } from '@/hooks/use-install-path'
import { useInstallReconcile } from '@/hooks/use-install-reconcile'
import { NotFound } from '@/views/NotFound'
import { NewInstallSectionLayout } from './NewInstallSectionLayout'

export const NewInstallReconcile = () => {
  const { org } = useInstallPage()
  const count = useInstallReconcile().data?.freezes?.length

  if (!org) return null
  if (!org.features?.reconcile) return <NotFound />

  return (
    <NewInstallSectionLayout
      title="Reconcile"
      path="/reconcile"
      tabs={[
        { path: '/', text: 'Overview' },
        { path: '/live', text: 'Live' },
        { path: '/history', text: 'History' },
        { path: '/freezes', text: count ? `Freezes (${count})` : 'Freezes' },
      ]}
    />
  )
}

export const NewInstallReconcileOverview = () => {
  const { install } = useInstallPage()
  return (
    <>
      <PageTitle segments={['Reconcile', install?.name]} />
      <InstallReconcile />
    </>
  )
}

export const NewInstallReconcileLive = () => {
  const { install } = useInstallPage()
  return (
    <>
      <PageTitle segments={['Live reconcile', install?.name]} />
      <InstallReconcile live />
    </>
  )
}

export const NewInstallReconcileFreezes = () => {
  const { install } = useInstallPage()
  return (
    <>
      <PageTitle segments={['Reconcile freezes', install?.name]} />
      <InstallReconcile freezes />
    </>
  )
}

export const NewInstallReconcileHistory = () => {
  const { install } = useInstallPage()
  return (
    <>
      <PageTitle segments={['Reconcile history', install?.name]} />
      <ReconcileHistory />
    </>
  )
}
