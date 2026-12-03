export default {
  title: 'Features / Tours / Player',
}

import { useState } from 'react'
import { Button } from '@/components/common/Button'
import { Text } from '@/components/common/Text'
import { tourSchema, type TTourRole } from '@/lib/tours'
import { TourPlayer } from './TourPlayer'

const tour = tourSchema.parse({
  id: 'story-tour',
  version: 1,
  name: 'Story tour',
  publishedAt: '2026-12-01',
  trigger: { route: '/:orgId' },
  steps: [
    {
      title: 'Welcome to Acme',
      body: 'A step with no target sits in the middle of the screen.',
    },
    {
      target: 'main-nav.apps',
      title: 'Apps',
      body: 'Steps point at an element by its data-tour key.',
      placement: 'right',
    },
    {
      target: 'topbar.search',
      title: 'Search',
      body: 'Jump to any page, app, or install.',
      shortcut: 'mod+k',
    },
    {
      target: 'main-nav.team',
      title: 'Invite your team',
      body: 'Only admins see this step.',
      placement: 'right',
      roles: ['org_admin'],
    },
  ],
})

const MockPage = () => (
  <div className="flex h-[480px] rounded-lg border overflow-hidden">
    <aside className="flex w-48 flex-col gap-1 border-r p-3">
      {['Dashboard', 'Apps', 'Team'].map((label) => (
        <span
          key={label}
          data-tour={`main-nav.${label.toLowerCase()}`}
          className="rounded-md px-2 py-1.5"
        >
          <Text>{label}</Text>
        </span>
      ))}
    </aside>
    <div className="flex flex-1 flex-col">
      <header className="flex h-14 items-center justify-end border-b px-4">
        <Button data-tour="topbar.search" variant="secondary" size="sm">
          Search
        </Button>
      </header>
    </div>
  </div>
)

const Demo = ({ role }: { role: TTourRole }) => {
  const [isOpen, setIsOpen] = useState(false)
  const [lastClose, setLastClose] = useState<string>()

  return (
    <div className="flex flex-col gap-4 p-6">
      <div className="flex items-center gap-3">
        <Button variant="primary" onClick={() => setIsOpen(true)}>
          Start tour
        </Button>
        {lastClose ? (
          <Text variant="subtext" theme="neutral">
            Closed: {lastClose}
          </Text>
        ) : null}
      </div>
      <MockPage />
      <TourPlayer
        tour={tour}
        role={role}
        isOpen={isOpen}
        onClose={(reason) => {
          setIsOpen(false)
          setLastClose(reason)
        }}
      />
    </div>
  )
}

export const Admin = () => <Demo role="org_admin" />

export const ReadOnly = () => <Demo role="org_read_only" />
