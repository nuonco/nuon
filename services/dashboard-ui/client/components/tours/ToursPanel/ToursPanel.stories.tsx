export default {
  title: 'Features / Tours / Tours panel',
}

import { useState } from 'react'
import { TOURS } from '@/content/tours'
import type { TTourProgress } from '@/lib/tours'
import { ToursPanel } from './ToursPanel'

const Demo = ({
  initialProgress = {},
}: {
  initialProgress?: TTourProgress
}) => {
  const [progress, setProgress] = useState(initialProgress)

  return (
    <ToursPanel
      isVisible
      panelId="tours-story"
      tours={TOURS}
      progress={progress}
      userRole="org_admin"
      onStart={(tour) =>
        setProgress((p) => ({
          ...p,
          [tour.id]: { version: tour.version, status: 'completed' },
        }))
      }
    />
  )
}

export const Default = () => <Demo />

export const WithProgress = () => (
  <Demo
    initialProgress={{
      'dashboard-intro': { version: 1, status: 'completed' },
      'app-branches': { version: 1, status: 'dismissed' },
    }}
  />
)
