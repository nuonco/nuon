import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useContext, useEffect, useRef, useState } from 'react'
import type { TConfigDiffFocus } from '@/components/approvals/plan-diffs/config-diff-focus'
import { useOrg } from '@/hooks/use-org'
import { AppContext } from '@/providers/app-provider'
import { scrollElementIntoView } from '@/utils/scroll'
import { getAppConfigDiff } from '@/lib'
import {
  extractSections,
  computeSummary,
} from '@/components/approvals/plan-diffs/app-config/AppConfigDiff'
import { AppConfigDiffCard } from './AppConfigDiffCard'

interface IAppConfigDiffContainer {
  appConfigId: string
  oldConfigId?: string
  appId?: string
  className?: string
  focus?: TConfigDiffFocus | null
}

export const AppConfigDiffContainer = ({
  appConfigId,
  oldConfigId,
  appId: appIdProp,
  className,
  focus,
}: IAppConfigDiffContainer) => {
  const { org } = useOrg()
  const appCtx = useContext(AppContext)
  const appId = appIdProp || appCtx?.app?.id
  const cardRef = useRef<HTMLDivElement>(null)
  const [cardOpen, setCardOpen] = useState(true)

  const {
    data: diffData,
    isLoading,
    isError,
  } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['app-config-diff', org?.id, appId, appConfigId, oldConfigId],
    queryFn: () =>
      getAppConfigDiff({
        orgId: org!.id,
        appId: appId!,
        configId: appConfigId,
        oldConfigId: oldConfigId || undefined,
      }),
    enabled: !!org?.id && !!appId && !!appConfigId,
    retry: 1,
  })

  useEffect(() => {
    if (!focus) return
    setCardOpen(true)
    const timer = setTimeout(() => {
      scrollElementIntoView(cardRef.current, { block: 'start' })
    }, 60)
    return () => clearTimeout(timer)
  }, [focus?.nonce])

  const sections = diffData?.diff ? extractSections(diffData.diff) : []
  const summary =
    sections.length > 0 ? computeSummary(sections) : diffData?.summary || null

  return (
    <div ref={cardRef} className="scroll-mt-4">
      <AppConfigDiffCard
        sections={sections}
        summary={summary}
        isLoading={isLoading && !diffData}
        isError={isError && !diffData}
        isOpen={cardOpen}
        focus={focus}
        className={className}
      />
    </div>
  )
}
