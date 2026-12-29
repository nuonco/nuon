import { Navigate, useParams } from 'react-router'
import { PullRequestList } from '@/components/pull-requests/PullRequestList'
import { useApp } from '@/hooks/use-app'
import { useOrg } from '@/hooks/use-org'
import { usePRPreviewUI } from '@/hooks/use-pr-preview-ui'
import { PageTitle } from '@/components/navigation/PageTitle'
import { BranchTabPage } from './tabs/BranchTabPage'

export const PullRequests = () => {
  const enabled = usePRPreviewUI()
  const { org } = useOrg()
  const { app } = useApp()
  const params = useParams()
  const branchId = params.branchId ?? ''

  if (org && !enabled) {
    return (
      <>
        <PageTitle segments={['Pull requests', app?.name]} />
        <Navigate
          to={`/${org.id}/apps/${app?.id}/branches/${branchId}`}
          replace
        />
      </>
    )
  }

  return (
    <BranchTabPage
      tab="Pull requests"
      tabPath="pull-requests"
      heading="Pull requests"
      subheading="Open pull requests targeting this branch."
    >
      <PullRequestList />
    </BranchTabPage>
  )
}
