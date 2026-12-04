import { api } from '@/lib/api'
import { buildQueryParams } from '@/utils/build-query-params'
import type {
  TAppCloudConnection,
  TAppVCSConnection,
  TAppVCSConnectionReposResponse,
  TPaginationParams,
  TVCSBranch,
} from '@/types'

export const getAppVCSConnections = ({
  orgId,
  appId,
  limit,
  offset,
}: { orgId: string; appId: string } & TPaginationParams) =>
  api<TAppVCSConnection[]>({
    orgId,
    path: `apps/${appId}/vcs-connections${buildQueryParams({ limit, offset })}`,
    paginated: true,
  })

export const getAppVCSConnectionRepos = ({
  orgId,
  appId,
  connectionId,
}: {
  orgId: string
  appId: string
  connectionId: string
}) =>
  api<TAppVCSConnectionReposResponse>({
    orgId,
    path: `apps/${appId}/vcs-connections/${connectionId}/repos`,
  })

export const getAppVCSConnectionBranches = ({
  orgId,
  appId,
  connectionId,
  owner,
  repo,
}: {
  orgId: string
  appId: string
  connectionId: string
  owner: string
  repo: string
}) =>
  api<TVCSBranch[]>({
    orgId,
    path: `apps/${appId}/vcs-connections/${connectionId}/branches${buildQueryParams({ owner, repo })}`,
  })

export const getAppCloudConnections = ({
  orgId,
  appId,
  limit,
  offset,
}: { orgId: string; appId: string } & TPaginationParams) =>
  api<TAppCloudConnection[]>({
    orgId,
    path: `apps/${appId}/cloud-connections${buildQueryParams({ limit, offset })}`,
    paginated: true,
  })
