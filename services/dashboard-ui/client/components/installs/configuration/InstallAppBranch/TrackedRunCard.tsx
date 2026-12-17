import { Card } from '@/components/common/Card'
import { Text } from '@/components/common/Text'
import { BranchRunCommit } from '@/components/branches/BranchRunCommit'
import type { TAppBranchRun } from '@/types'
import { vcsRepo } from '@/utils/vcs-urls'

export interface ITrackedRunCard {
  emptyMessage: string
  href?: string
  isLoading?: boolean
  label: string
  repo?: string
  run?: TAppBranchRun
}

export const TrackedRunCard = ({
  emptyMessage,
  href,
  isLoading,
  label,
  repo,
  run,
}: ITrackedRunCard) => {
  const commit = run?.vcs_connection_commit
  const commitRepo = vcsRepo(run?.app_branch_config) ?? repo

  return (
    <Card className="!p-4 !gap-3">
      <Text variant="body" weight="strong">
        {label}
      </Text>
      {run ? (
        <BranchRunCommit
          status={run.status}
          href={href}
          message={commit?.message?.split('\n')[0]}
          author={commit?.author_name}
          avatarUrl={commit?.author_avatar_url}
          sha={commit?.sha ?? run.head_sha}
          repo={commitRepo}
          createdAt={run.created_at}
        />
      ) : isLoading ? (
        <Text variant="subtext" loading loadingWidth={36} />
      ) : (
        <Text variant="subtext" theme="neutral">
          {emptyMessage}
        </Text>
      )}
    </Card>
  )
}
