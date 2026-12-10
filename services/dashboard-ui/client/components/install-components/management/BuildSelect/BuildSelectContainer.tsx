import { useState, useEffect, useCallback } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useOrg } from '@/hooks/use-org'
import { getInstallComponentBuilds } from '@/lib'
import type { TBuild } from '@/types'
import {
  BuildSelect,
  buildMatchesInstallBranch,
  isDeployableBuild,
} from './BuildSelect'

interface IBuildSelectContainer {
  installId: string
  componentId: string
  componentType?: string
  selectedBuildId?: string
  currentBuildId?: string
  currentDeployStatus?: string
  installAppConfigId?: string
  installAppBranchId?: string
  onSelectBuild: (buildId: string) => void
  onClose: () => void
}

export const BuildSelectContainer = ({
  installId,
  componentId,
  componentType,
  selectedBuildId,
  currentBuildId,
  currentDeployStatus,
  installAppConfigId,
  installAppBranchId,
  onSelectBuild,
}: IBuildSelectContainer) => {
  const { org } = useOrg()
  const [allBuilds, setAllBuilds] = useState<TBuild[]>([])
  const [currentPage, setCurrentPage] = useState(0)
  const [isLoadingMore, setIsLoadingMore] = useState(false)
  const [hasMorePages, setHasMorePages] = useState(true)
  const limit = 25

  const {
    data: buildsResult,
    isLoading,
    isFetching,
    error,
  } = useQuery({
    queryKey: [
      'install-component-builds',
      org?.id,
      installId,
      componentId,
      currentPage,
    ],
    queryFn: () =>
      getInstallComponentBuilds({
        orgId: org.id,
        installId,
        componentId,
        offset: currentPage * limit,
        limit,
      }),
    enabled: !!org?.id && !!installId && !!componentId,
    placeholderData: keepPreviousData,
  })

  useEffect(() => {
    if (buildsResult) {
      const builds = buildsResult.data
      if (currentPage === 0) {
        setAllBuilds(builds)
      } else {
        setAllBuilds((prev) => {
          const existingIds = new Set(prev.map((build) => build.id))
          const newBuilds = builds.filter((build) => !existingIds.has(build.id))
          return [...prev, ...newBuilds]
        })
      }

      setHasMorePages(buildsResult.pagination?.hasNext ?? false)

      if (isLoadingMore) {
        setTimeout(() => setIsLoadingMore(false), 800)
      }
    }
  }, [buildsResult, currentPage, isLoadingMore])

  useEffect(() => {
    const hasDeployableBuild = allBuilds.some(
      (build) =>
        isDeployableBuild(build, installAppBranchId) &&
        buildMatchesInstallBranch(build, installAppBranchId)
    )
    if (
      allBuilds.length > 0 &&
      !hasDeployableBuild &&
      hasMorePages &&
      !isFetching &&
      !isLoadingMore
    ) {
      setIsLoadingMore(true)
      setCurrentPage((prev) => prev + 1)
    }
  }, [allBuilds, hasMorePages, installAppBranchId, isFetching, isLoadingMore])

  const handleScroll = useCallback(
    (e: React.UIEvent<HTMLDivElement>) => {
      const { scrollTop, scrollHeight, clientHeight } = e.currentTarget
      const isNearBottom = scrollTop + clientHeight >= scrollHeight - 100

      if (
        isNearBottom &&
        !isLoading &&
        !isFetching &&
        !isLoadingMore &&
        hasMorePages
      ) {
        setIsLoadingMore(true)
        setCurrentPage((prev) => prev + 1)
      }
    },
    [isLoading, isFetching, isLoadingMore, hasMorePages]
  )

  return (
    <BuildSelect
      componentType={componentType}
      selectedBuildId={selectedBuildId}
      currentBuildId={currentBuildId}
      currentDeployStatus={currentDeployStatus}
      installAppConfigId={installAppConfigId}
      installAppBranchId={installAppBranchId}
      onSelectBuild={onSelectBuild}
      builds={allBuilds}
      isLoading={isLoading}
      isLoadingMore={isLoadingMore}
      hasMorePages={hasMorePages}
      error={error as any}
      onScroll={handleScroll}
    />
  )
}
