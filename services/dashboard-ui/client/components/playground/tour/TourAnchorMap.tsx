import { useEffect, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Badge } from '@/components/common/Badge'
import { Text } from '@/components/common/Text'
import { TOUR_ANCHORS } from './tour-anchors'

type TFoundAnchor = { name: string; rect: DOMRect | null }

const measureAnchors = (): TFoundAnchor[] =>
  Object.entries(TOUR_ANCHORS).map(([name, anchor]) => ({
    name,
    rect: anchor.resolve()?.getBoundingClientRect() ?? null,
  }))

export const TourAnchorMap = ({ children }: { children: ReactNode }) => {
  const [anchors, setAnchors] = useState<TFoundAnchor[]>([])

  useEffect(() => {
    let raf = requestAnimationFrame(() => setAnchors(measureAnchors()))
    const update = () => {
      cancelAnimationFrame(raf)
      raf = requestAnimationFrame(() => setAnchors(measureAnchors()))
    }
    const interval = window.setInterval(update, 1000)
    window.addEventListener('resize', update)
    window.addEventListener('scroll', update, true)
    return () => {
      cancelAnimationFrame(raf)
      window.clearInterval(interval)
      window.removeEventListener('resize', update)
      window.removeEventListener('scroll', update, true)
    }
  }, [])

  return (
    <>
      {children}
      {createPortal(
        <>
          {anchors
            .filter((anchor) => anchor.rect)
            .map(({ name, rect }) => (
              <div
                key={name}
                aria-hidden="true"
                className="pointer-events-none fixed z-[9990] rounded-md outline-2 outline-dashed outline-primary-500"
                style={{
                  top: rect.top,
                  left: rect.left,
                  width: rect.width,
                  height: rect.height,
                }}
              >
                <span className="absolute -top-2.5 left-1 rounded bg-primary-600 px-1 font-mono text-[10px] leading-4 text-on-primary">
                  {name}
                </span>
              </div>
            ))}
          <div className="fixed bottom-4 right-4 z-[9991] w-80 flex flex-col gap-2 rounded-lg border bg-background p-3 shadow-[0px_1px_2px_0px_rgba(0,0,0,0.08),0px_10px_32px_0px_rgba(0,0,0,0.08)]">
            <Text variant="label" weight="strong">
              Anchors on this page
            </Text>
            {anchors.map(({ name, rect }) => (
              <span
                key={name}
                className="flex items-center justify-between gap-2"
              >
                <Text family="mono" variant="label">
                  {name}
                </Text>
                <Badge size="sm" theme={rect ? 'success' : 'neutral'}>
                  {rect ? 'Found' : 'Not on page'}
                </Badge>
              </span>
            ))}
          </div>
        </>,
        document.body
      )}
    </>
  )
}
