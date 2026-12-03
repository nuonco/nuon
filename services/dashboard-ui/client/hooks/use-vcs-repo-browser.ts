import { useState, useEffect } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  getAppVCSConnections,
  getAppVCSConnectionRepos,
  getAppVCSConnectionBranches,
} from '@/lib'
import type { TAPIError, TAppVCSConnection, TVCSConnectionRepo } from '@/types'

const retryVCSRequest = (failureCount: number, error: TAPIError) => {
  const status = error?.status
  if (status && status >= 400 && status < 500) return false
  return failureCount < 2
}

const vcsErrorMessage = (error: TAPIError | null, fallback: string) => {
  if (!error) return null
  if (error.status === 403 || error.status === 404)
    return 'You do not have access to this app’s GitHub connections.'
  return error.description || error.error || fallback
}

export const savedRepoEntry = (
  fullName: string,
  isPrivate: boolean,
  defaultBranch = 'main'
) =>
  ({
    full_name: fullName,
    name: fullName.split('/').slice(1).join('/') || fullName,
    private: isPrivate,
    default_branch: defaultBranch,
  }) as TVCSConnectionRepo

const allConnections = async (orgId: string, appId: string) => {
  const connections: TAppVCSConnection[] = []
  for (let offset = 0; ; ) {
    const page = await getAppVCSConnections({
      orgId,
      appId,
      limit: 100,
      offset,
    })
    connections.push(...page.data)
    if (!page.pagination.hasNext) return connections
    offset += page.pagination.limit
  }
}

export function useVcsRepoBrowser({
  orgId,
  appId,
  enabled = true,
  initialConnectionId,
  initialRepo,
  initialRepoPrivate = false,
  initialBranch = 'main',
}: {
  orgId: string
  appId: string
  enabled?: boolean
  initialConnectionId?: string
  initialRepo?: string
  initialRepoPrivate?: boolean
  initialBranch?: string
}) {
  const ready = enabled && !!orgId && !!appId

  const {
    data: vcsConnections = [],
    isLoading: loadingConnections,
    error: connectionsError,
  } = useQuery({
    queryKey: ['app-vcs-connections', orgId, appId],
    queryFn: () => allConnections(orgId, appId),
    enabled: ready,
    retry: retryVCSRequest,
  })

  const [vcsConnectionId, setVcsConnectionId] = useState(
    initialConnectionId ?? ''
  )
  const [selectedRepo, setSelectedRepo] = useState<TVCSConnectionRepo | null>(
    initialRepo ? savedRepoEntry(initialRepo, initialRepoPrivate) : null
  )
  const [selectedBranch, setSelectedBranch] = useState(initialBranch)

  useEffect(() => {
    if (vcsConnectionId || vcsConnections.length === 0) return
    const owner = initialRepo?.split('/')[0]?.toLowerCase()
    const match = vcsConnections.find(
      (c) => owner && c.github_account_name.toLowerCase() === owner
    )
    setVcsConnectionId((match ?? vcsConnections[0]).id)
  }, [vcsConnections, vcsConnectionId, initialRepo])

  const selectConnection = (id: string) => {
    if (id === vcsConnectionId) return
    setVcsConnectionId(id)
    setSelectedRepo(null)
  }

  const {
    data: reposData,
    isLoading: loadingRepos,
    error: reposQueryError,
  } = useQuery({
    queryKey: ['app-vcs-repos', orgId, appId, vcsConnectionId],
    queryFn: () =>
      getAppVCSConnectionRepos({ orgId, appId, connectionId: vcsConnectionId }),
    enabled: ready && !!vcsConnectionId,
    retry: retryVCSRequest,
  })

  const repos: TVCSConnectionRepo[] = reposData?.repositories
    ? [...reposData.repositories]
        .sort((a, b) => a.full_name.localeCompare(b.full_name))
        .map((r) => r as TVCSConnectionRepo)
    : []

  useEffect(() => {
    if (!reposData) return
    if (selectedRepo) {
      const match = repos.find(
        (r) =>
          r.full_name.toLowerCase() === selectedRepo.full_name.toLowerCase()
      )
      if (match && match !== selectedRepo) setSelectedRepo(match)
      return
    }
    if (repos.length > 0) setSelectedRepo(repos[0])
  }, [reposData])

  const [owner, ...nameParts] = selectedRepo?.full_name?.split('/') ?? []
  const repoName = nameParts.join('/')
  const connection = vcsConnections.find((c) => c.id === vcsConnectionId)
  const ownedByConnection =
    !!owner &&
    connection?.github_account_name.toLowerCase() === owner.toLowerCase()

  const {
    data: branches = [],
    isLoading: loadingBranches,
    error: branchesQueryError,
  } = useQuery({
    queryKey: [
      'app-vcs-branches',
      orgId,
      appId,
      vcsConnectionId,
      owner,
      repoName,
    ],
    queryFn: () =>
      getAppVCSConnectionBranches({
        orgId,
        appId,
        connectionId: vcsConnectionId,
        owner: owner!,
        repo: repoName,
      }),
    enabled: ready && ownedByConnection && !!repoName,
    retry: retryVCSRequest,
  })

  useEffect(() => {
    if (branches.length === 0) return
    const target = initialBranch || selectedRepo?.default_branch || 'main'
    const match = branches.find((b) => b.name === target)
    setSelectedBranch(match ? match.name : branches[0].name)
  }, [branches, initialBranch])

  return {
    vcsConnections,
    loadingConnections,
    connectionsError: vcsErrorMessage(
      connectionsError as TAPIError | null,
      'Failed to load GitHub connections.'
    ),
    vcsConnectionId,
    setVcsConnectionId: selectConnection,
    repos,
    loadingRepos: loadingConnections || loadingRepos,
    reposError: vcsErrorMessage(
      reposQueryError as TAPIError | null,
      'Failed to load repositories. Please check your VCS connection.'
    ),
    branches,
    loadingBranches,
    branchesError: vcsErrorMessage(
      branchesQueryError as TAPIError | null,
      'Failed to load branches. Please try again.'
    ),
    selectedRepo,
    setSelectedRepo,
    selectedBranch,
    setSelectedBranch,
  }
}
