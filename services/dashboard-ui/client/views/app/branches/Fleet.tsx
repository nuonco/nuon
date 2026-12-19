import { CreateBranchButton } from '@/components/branches/CreateBranchModal'
import { AppFleet } from '@/components/fleet/AppFleet'
import { ReorderFleetBranchesButton } from '@/components/fleet/ReorderFleetBranches'
import { ListPage } from '@/components/layout/ListPage'
import { Breadcrumbs } from '@/components/navigation/Breadcrumb'
import { PageTitle } from '@/components/navigation/PageTitle'
import { useApp } from '@/hooks/use-app'
import { useFleetBranchOrder } from '@/hooks/use-fleet-branch-order'
import { useNewAppIA } from '@/hooks/use-new-app-ia'
import { useOrg } from '@/hooks/use-org'

export const Fleet = () => {
  const { org } = useOrg()
  const { app } = useApp()
  const hasNewAppIA = useNewAppIA()
  const [branchOrder, saveBranchOrder] = useFleetBranchOrder(app?.id)

  return (
    <>
      <PageTitle segments={['Fleet', app?.name]} />
      <Breadcrumbs
        breadcrumbs={[
          { path: `/${org?.id}`, text: org?.name },
          { path: `/${org?.id}/apps`, text: 'Apps' },
          { path: `/${org?.id}/apps/${app?.id}`, text: app?.name },
          ...(hasNewAppIA
            ? []
            : [
                { path: `/${org?.id}/apps/${app?.id}/branches`, text: 'Fleet' },
              ]),
        ]}
      />
      <ListPage
        title="Fleet"
        description="Installs grouped by app branch and install group, with rollout, health, and runner state."
        actions={
          <ReorderFleetBranchesButton
            order={branchOrder}
            onSave={saveBranchOrder}
          />
        }
        createAction={<CreateBranchButton variant="primary" />}
      >
        <AppFleet
          emptyAction={<CreateBranchButton />}
          branchOrder={branchOrder}
        />
      </ListPage>
    </>
  )
}
