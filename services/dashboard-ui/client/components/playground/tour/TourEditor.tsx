import { useMemo, useState, type ReactNode } from 'react'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Editor } from '@/components/common/Editor'
import { Text } from '@/components/common/Text'
import { SectionHeader } from '@/components/layout/SectionHeader'
import { TourPlayer } from './TourPlayer'
import { TOUR_ANCHORS } from './tour-anchors'
import { stepsForRole, type TTour, type TTourRole } from './tour-schema'
import { validateTourJSON } from './validate-tour'

export interface ITourEditor {
  initialTour: TTour
  role: TTourRole
  children: ReactNode
}

export const TourEditor = ({ initialTour, role, children }: ITourEditor) => {
  const [text, setText] = useState(() => JSON.stringify(initialTour, null, 2))
  const [playing, setPlaying] = useState<TTour | null>(null)
  const { tour, errors } = useMemo(() => validateTourJSON(text), [text])
  const stepCount = tour ? stepsForRole(tour, role).length : 0

  return (
    <div className="flex h-full min-h-0">
      <aside className="w-[420px] shrink-0 border-r flex flex-col gap-4 p-4 overflow-y-auto">
        <SectionHeader
          title="Tour JSON"
          description="Edit the tour, then play it against the page."
        />
        <Editor
          language="json"
          value={text}
          onChange={setText}
          minHeight={320}
          maxHeight={520}
        />
        {errors.length ? (
          <Banner theme="error">
            <span className="flex flex-col gap-1">
              {errors.map((error) => (
                <Text key={error} variant="subtext">
                  {error}
                </Text>
              ))}
            </span>
          </Banner>
        ) : (
          <Text variant="subtext" theme="neutral">
            Valid tour. {stepCount} {stepCount === 1 ? 'step' : 'steps'} for
            this role.
          </Text>
        )}
        <Button
          variant="primary"
          className="w-fit"
          disabled={!tour || stepCount === 0}
          tooltipProps={
            !tour || stepCount === 0
              ? {
                  position: 'right',
                  tipContent: !tour
                    ? 'Fix the errors above to play this tour.'
                    : 'No steps apply to this role.',
                }
              : undefined
          }
          onClick={() => tour && setPlaying(tour)}
        >
          Play tour
        </Button>

        <div className="flex flex-col gap-2 border-t pt-4">
          <Text variant="label" weight="strong">
            Anchors you can target
          </Text>
          {Object.entries(TOUR_ANCHORS).map(([name, anchor]) => (
            <span key={name} className="flex flex-col">
              <Text family="mono" variant="label">
                {name}
              </Text>
              <Text variant="label" theme="neutral">
                {anchor.description}
              </Text>
            </span>
          ))}
        </div>
      </aside>
      <div className="flex-1 min-w-0 overflow-hidden">{children}</div>
      {playing ? (
        <TourPlayer
          tour={playing}
          role={role}
          isOpen
          onClose={() => setPlaying(null)}
        />
      ) : null}
    </div>
  )
}
