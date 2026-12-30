import { useMemo, useRef, type KeyboardEvent } from 'react'
import { Avatar } from '@/components/common/Avatar'
import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Link } from '@/components/common/Link'
import { SearchInput } from '@/components/common/SearchInput'
import { Skeleton } from '@/components/common/Skeleton'
import { Text } from '@/components/common/Text'
import type { TOrg } from '@/types'
import { cn } from '@/utils/classnames'
import { OrgSummary } from './OrgSummary'

const LoadingOrgSummary = () => {
  return (
    <div className="flex gap-4 items-center p-2 w-full">
      <Avatar size="xl" isLoading />
      <div className="flex flex-col gap-1 transition-all w-full">
        <Skeleton height="14px" width="80%" />
        <Skeleton height="14px" width="40%" />
      </div>
    </div>
  )
}

interface IOrgsNav {
  orgs?: TOrg[]
  favoriteOrgIds?: string[]
  onToggleFavorite?: (orgId: string) => void
  isLoading: boolean
  searchTerm: string
  onSearchChange: (value: string) => void
  onLoadMore: () => void
  showSearch: boolean
  showLoadMore: boolean
}

export const OrgsNav = ({
  orgs,
  favoriteOrgIds = [],
  onToggleFavorite,
  isLoading,
  searchTerm,
  onSearchChange,
  onLoadMore,
  showSearch,
  showLoadMore,
}: IOrgsNav) => {
  const searchInputRef = useRef<HTMLInputElement>(null)
  const listRef = useRef<HTMLDivElement>(null)

  const favoriteSet = useMemo(() => new Set(favoriteOrgIds), [favoriteOrgIds])
  const sortedOrgs = useMemo(() => {
    if (!orgs?.length || favoriteSet.size === 0) return orgs
    const favorites: TOrg[] = []
    const others: TOrg[] = []
    for (const o of orgs) {
      if (o?.id && favoriteSet.has(o.id)) favorites.push(o)
      else others.push(o)
    }
    return [...favorites, ...others]
  }, [orgs, favoriteSet])

  const focusLinkAt = (index: number) => {
    const links = listRef.current?.querySelectorAll<HTMLAnchorElement>('a')
    if (!links?.length) return
    const wrapped = ((index % links.length) + links.length) % links.length
    links[wrapped]?.focus()
  }

  const handleSearchKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      e.stopPropagation()
      focusLinkAt(0)
    }
  }

  const handleLinkKeyDown = (
    e: KeyboardEvent<HTMLAnchorElement>,
    idx: number
  ) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      e.stopPropagation()
      focusLinkAt(idx + 1)
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      e.stopPropagation()
      if (idx === 0) {
        searchInputRef.current?.focus()
      } else {
        focusLinkAt(idx - 1)
      }
    }
  }

  return (
    <div className="w-full">
      {showSearch ? (
        <div className="p-2 w-full">
          <SearchInput
            ref={searchInputRef}
            labelClassName="md:!min-w-full md:!w-full"
            className="md:!min-w-full md:!w-full"
            placeholder="Search org by name..."
            value={searchTerm}
            onChange={onSearchChange}
            onKeyDown={handleSearchKeyDown}
          />
        </div>
      ) : null}
      {isLoading ? (
        Array.from({ length: 5 }).map((_, i) => <LoadingOrgSummary key={i} />)
      ) : sortedOrgs?.length ? (
        <div ref={listRef}>
          {sortedOrgs.map((o, idx) => {
            const isFavorite = !!o?.id && favoriteSet.has(o.id)
            return (
              <div key={o?.id} className="group relative w-full">
                <Link
                  className={cn(
                    '!h-fit !block w-full',
                    onToggleFavorite && o?.id && '!pr-9'
                  )}
                  href={`/${o?.id}`}
                  variant="ghost"
                  onKeyDown={(e) => handleLinkKeyDown(e, idx)}
                >
                  <OrgSummary org={o} />
                </Link>
                {onToggleFavorite && o?.id ? (
                  <Button
                    type="button"
                    variant="ghost"
                    className={cn(
                      'absolute right-1.5 top-1/2 -translate-y-1/2 !px-1.5 !py-1.5 transition-opacity focus:!shadow-none focus-visible:!shadow-[0_0_0_1px_var(--background),0_0_0_3px_var(--focus-ring)]',
                      isFavorite
                        ? 'opacity-100'
                        : 'opacity-0 group-hover:opacity-100 focus-visible:opacity-100'
                    )}
                    aria-label={
                      isFavorite
                        ? `Remove ${o.name} from favorites`
                        : `Add ${o.name} to favorites`
                    }
                    aria-pressed={isFavorite}
                    onClick={(e) => {
                      e.preventDefault()
                      e.stopPropagation()
                      onToggleFavorite(o.id)
                    }}
                  >
                    <Icon
                      variant="StarIcon"
                      weight={isFavorite ? 'fill' : 'regular'}
                      className={cn(
                        isFavorite
                          ? 'text-amber-500 dark:text-amber-400'
                          : 'text-neutral-400 dark:text-neutral-500'
                      )}
                    />
                  </Button>
                ) : null}
              </div>
            )
          })}
        </div>
      ) : (
        <div className="flex flex-col items-center text-center w-full px-2 py-4">
          <Text variant="base" weight="strong">
            No org found
          </Text>
          <Text variant="subtext" theme="neutral">
            Clear your search and try again
          </Text>
        </div>
      )}
      {showLoadMore ? (
        <Button
          className="w-full justify-center mt-4"
          onClick={onLoadMore}
          variant="ghost"
        >
          Load more
        </Button>
      ) : null}
    </div>
  )
}
