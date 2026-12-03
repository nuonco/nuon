import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { SearchInput } from '@/components/common/SearchInput'
import { Text } from '@/components/common/Text'
import { SpotlightResultItem } from '@/components/spotlight/SpotlightResultItem'
import type { SpotlightResult } from '@/components/spotlight/types'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import { useSurfaces } from '@/hooks/use-surfaces'
import { toursForUser } from './ToursPanel'
import type { TTourUser } from './tour-eligibility'
import type { TTour } from './tour-schema'
import { tourStore } from './tour-store'

const matches = (tour: TTour, query: string) => {
  const q = query.trim().toLowerCase()
  if (!q) return false
  const haystack = `${tour.name} ${tour.description ?? ''}`.toLowerCase()
  return (
    'tour'.startsWith(q) ||
    q.split(/\s+/).every((word) => word === 'tour' || haystack.includes(word))
  )
}

export interface ITourSearchModal extends IModal {
  user: TTourUser
  initialQuery?: string
}

export const TourSearchModal = ({
  user,
  initialQuery = 'tour',
  ...props
}: ITourSearchModal) => {
  const [query, setQuery] = useState(initialQuery)
  const [activeIndex, setActiveIndex] = useState(0)
  const { modals, removeModal } = useSurfaces()
  const inputWrapperRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const t = setTimeout(() => {
      inputWrapperRef.current?.querySelector('input')?.focus()
    }, 200)
    return () => clearTimeout(t)
  }, [])

  const results: SpotlightResult[] = useMemo(
    () =>
      toursForUser(user)
        .filter((tour) => matches(tour, query))
        .map((tour) => ({
          label: `Start tour: ${tour.name}`,
          subtitle: tour.description,
          tag: 'tour',
          icon: 'SignpostIcon',
          action: () => tourStore.start(tour.id),
        })),
    [user, query]
  )

  const select = (result: SpotlightResult) => {
    modals.forEach((modal) => removeModal(modal.id))
    requestAnimationFrame(() => result.action?.())
  }

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      setActiveIndex((i) => Math.min(i + 1, results.length - 1))
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      setActiveIndex((i) => Math.max(i - 1, 0))
    } else if (e.key === 'Enter' && results[activeIndex]) {
      e.preventDefault()
      select(results[activeIndex])
    }
  }

  return (
    <Modal
      size="lg"
      showHeader={false}
      showFooter={false}
      {...props}
      className="!mt-[15vh] !mb-auto"
      childrenClassName="!p-0 !gap-0"
    >
      <div ref={inputWrapperRef} className="p-4 border-b" onKeyDown={onKeyDown}>
        <SearchInput
          className="w-full bg-transparent"
          labelClassName="w-full"
          placeholder="Search pages, apps, installs, components, actions…"
          value={query}
          onChange={(value) => {
            setQuery(value)
            setActiveIndex(0)
          }}
          onClear={() => setQuery('')}
          autoFocus
        />
      </div>
      <div className="flex flex-col gap-0.5 px-2 py-2">
        {results.length ? (
          <>
            <Text variant="label" theme="neutral" className="px-2 py-1">
              Tours
            </Text>
            {results.map((result, index) => (
              <SpotlightResultItem
                key={result.label}
                result={result}
                index={index}
                isActive={index === activeIndex}
                onSelect={() => select(result)}
                onHover={() => setActiveIndex(index)}
              />
            ))}
          </>
        ) : (
          <Text variant="subtext" theme="neutral" className="px-2 py-3">
            Type “tour” or a tour name to see tours.
          </Text>
        )}
      </div>
    </Modal>
  )
}
