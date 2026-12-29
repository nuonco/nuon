import { useEffect, useMemo, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useOrg } from '@/hooks/use-org'
import { getActions, getAppBranches, getComponents, getInstalls } from '@/lib'
import type { TargetKind } from '../types'
import {
  EntityMultiSelect,
  PAGE_LIMIT,
  type EntityOption,
} from './EntityMultiSelect'

export const EntityMultiSelectContainer = ({
  kind,
  appId,
  selectedIds,
  onChange,
  disabled,
}: {
  kind: TargetKind
  appId?: string
  selectedIds: string[]
  onChange: (next: string[]) => void
  disabled?: boolean
}) => {
  const { org } = useOrg()
  const [search, setSearch] = useState('')
  const [resolvedNames, setResolvedNames] = useState<Record<string, string>>(
    {}
  )

  const needsApp =
    kind === 'components' || kind === 'actions' || kind === 'app_branches'
  const fetchEnabled = !needsApp || !!appId

  const searchQuery = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['match-picker-search', kind, org.id, appId ?? '', search],
    queryFn: () => fetchEntities({ kind, orgId: org.id, appId, q: search }),
    enabled: fetchEnabled,
  })

  const missingIds = useMemo(
    () => selectedIds.filter((id) => !resolvedNames[id]),
    [selectedIds, resolvedNames]
  )
  const lookupQuery = useQuery({
    placeholderData: keepPreviousData,
    queryKey: [
      'match-picker-lookup',
      kind,
      org.id,
      appId ?? '',
      missingIds.sort().join(','),
    ],
    queryFn: () => fetchEntities({ kind, orgId: org.id, appId }),
    enabled: fetchEnabled && missingIds.length > 0,
  })

  useEffect(() => {
    const items = searchQuery.data ?? []
    if (items.length === 0) return
    setResolvedNames((prev) => {
      let changed = false
      const next = { ...prev }
      for (const it of items) {
        if (!next[it.id]) {
          next[it.id] = it.name
          changed = true
        }
      }
      return changed ? next : prev
    })
  }, [searchQuery.data])

  useEffect(() => {
    const items = lookupQuery.data ?? []
    if (items.length === 0) return
    setResolvedNames((prev) => {
      let changed = false
      const next = { ...prev }
      for (const it of items) {
        if (!next[it.id]) {
          next[it.id] = it.name
          changed = true
        }
      }
      return changed ? next : prev
    })
  }, [lookupQuery.data])

  return (
    <EntityMultiSelect
      kind={kind}
      needsApp={needsApp}
      selectedIds={selectedIds}
      onChange={onChange}
      disabled={disabled}
      search={search}
      onSearchChange={setSearch}
      onSearchClear={() => setSearch('')}
      results={searchQuery.data ?? []}
      isLoading={searchQuery.isLoading}
      resolvedNames={resolvedNames}
    />
  )
}

const fetchEntities = async ({
  kind,
  orgId,
  appId,
  q,
}: {
  kind: TargetKind
  orgId: string
  appId?: string
  q?: string
}): Promise<EntityOption[]> => {
  switch (kind) {
    case 'installs': {
      const res = await getInstalls({ orgId, q, limit: PAGE_LIMIT })
      return (res.data ?? []).map((i) => ({
        id: i.id ?? '',
        name: i.name ?? '',
      }))
    }
    case 'components': {
      if (!appId) return []
      const res = await getComponents({ orgId, appId, q, limit: PAGE_LIMIT })
      return (res.data ?? []).map((c) => ({
        id: c.id ?? '',
        name: c.name ?? '',
      }))
    }
    case 'actions': {
      if (!appId) return []
      const res = await getActions({ orgId, appId, q, limit: PAGE_LIMIT })
      return (res.data ?? []).map((a) => ({
        id: a.id ?? '',
        name: a.name ?? '',
      }))
    }
    case 'app_branches': {
      if (!appId) return []
      const res = await getAppBranches({ orgId, appId, limit: PAGE_LIMIT })
      return (res.data ?? []).map((b) => ({
        id: b.id ?? '',
        name: b.name ?? '',
      }))
    }
  }
}
