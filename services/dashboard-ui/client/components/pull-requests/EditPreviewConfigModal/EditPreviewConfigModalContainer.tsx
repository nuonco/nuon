import { useQuery } from '@tanstack/react-query'
import type { IModal } from '@/components/surfaces/Modal'
import { useSurfaces } from '@/hooks/use-surfaces'
import { getPreviewInstallCandidates } from '@/lib'
import type { TAppBranchPreviewConfig, TInstall } from '@/types'
import type {
  TPlaygroundInstallCandidate,
  TPlaygroundPullRequest,
} from '../fixtures'
import { PullRequestConfigure } from '../PullRequestConfigure'

const candidateFromInstall = (
  install: TInstall
): TPlaygroundInstallCandidate => {
  const platform = install.aws_account
    ? 'aws'
    : install.gcp_account
      ? 'gcp'
      : install.azure_account
        ? 'azure'
        : 'cloud'
  const region =
    install.aws_account?.region ||
    install.gcp_account?.region ||
    install.azure_account?.location ||
    ''
  return {
    id: install.id,
    name: install.name,
    labels: install.labels ?? {},
    cloud_platform: platform,
    region,
  }
}

export const EditPreviewConfigModalContainer = ({
  pullRequest,
  orgId,
  appId,
  branchId,
  configId,
  onSave,
  ...props
}: {
  pullRequest: TPlaygroundPullRequest
  orgId: string
  appId: string
  branchId: string
  configId?: string
  onSave: (override: TAppBranchPreviewConfig) => void | Promise<unknown>
} & IModal) => {
  const { removeModal } = useSurfaces()
  const installs = useQuery({
    queryKey: [
      'preview-install-candidates',
      orgId,
      appId,
      branchId,
      configId,
    ],
    queryFn: () =>
      getPreviewInstallCandidates({ orgId, appId, branchId, configId }),
    enabled: !!orgId && !!appId && !!branchId,
  })

  return (
    <PullRequestConfigure
      pullRequest={pullRequest}
      installs={(installs.data?.installs ?? []).map(candidateFromInstall)}
      githubLocked
      modeDescription="Used for the preview run this starts. Later pushes still follow the branch preview config."
      onSave={onSave}
      onDone={() => removeModal(props.modalId)}
      {...props}
    />
  )
}
