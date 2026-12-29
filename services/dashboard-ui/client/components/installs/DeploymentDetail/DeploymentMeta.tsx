import { BranchRunCommit } from '@/components/branches/BranchRunCommit'
import { Card } from '@/components/common/Card'
import { CommitLink } from '@/components/common/GitReferenceLink'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { Text } from '@/components/common/Text'
import { humanize } from '@/utils/string-utils'

export type TDeploymentBranchMeta = {
  name: string
  href?: string
  runHref?: string
  sha?: string
  message?: string
  author?: string
  avatarUrl?: string
  createdAt?: string
  repo?: string
  isLoading?: boolean
}

export { useDeploymentRunBranch } from './use-deployment-run-branch'

const BranchCommit = ({ branch }: { branch: TDeploymentBranchMeta }) =>
  branch.message ? (
    <BranchRunCommit
      displayVariant="inline"
      href={branch.runHref}
      message={branch.message}
      author={branch.author}
      avatarUrl={branch.avatarUrl}
      sha={branch.sha}
      repo={branch.repo}
      createdAt={branch.createdAt}
      showStatus={false}
    />
  ) : (
    <CommitLink sha={branch.sha} repo={branch.repo} showIcon={false} />
  )

export const DeploymentMeta = ({
  type,
  branch,
  framed = false,
}: {
  type?: string
  branch?: TDeploymentBranchMeta
  framed?: boolean
}) => {
  if (!type && !branch) return null
  const fields = (
    <>
      {type ? <LabeledValue label="Type">{humanize(type)}</LabeledValue> : null}
      {branch && (branch.name || branch.isLoading) ? (
        <LabeledValue
          label="App branch"
          loading={branch.isLoading && !branch.name}
          loadingWidth={12}
        >
          {branch.href ? (
            <Link href={branch.href} textVariant="subtext">
              <Text as="span" variant="subtext" family="mono">
                {branch.name}
              </Text>
            </Link>
          ) : (
            <Text as="span" variant="subtext" family="mono">
              {branch.name}
            </Text>
          )}
        </LabeledValue>
      ) : null}
      {branch && (branch.isLoading || branch.sha || branch.message) ? (
        <LabeledValue
          label="Commit"
          className="!shrink grow basis-64 min-w-0 max-w-full"
          loading={branch.isLoading}
          loadingWidth={48}
        >
          <BranchCommit branch={branch} />
        </LabeledValue>
      ) : null}
    </>
  )
  if (!framed) return fields
  return (
    <Card className="!p-4 !shadow-none w-full">
      <div className="flex flex-wrap items-start gap-x-8 gap-y-4 [&>*]:shrink-0 [&>*]:whitespace-nowrap">
        {fields}
      </div>
    </Card>
  )
}
