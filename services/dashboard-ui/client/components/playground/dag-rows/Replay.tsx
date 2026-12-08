import { useEffect, useState, type ReactNode } from 'react'
import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { formatSpan } from './DagRows'

const TICK_MS = 100

export interface IReplay {
  end: number
  speed?: number
  children: (t: number) => ReactNode
}

export const Replay = ({ end, speed = 12, children }: IReplay) => {
  const [t, setT] = useState(0)
  const [playing, setPlaying] = useState(true)

  useEffect(() => {
    if (!playing) return
    const id = setInterval(() => {
      setT((current) => {
        const next = current + (TICK_MS / 1000) * speed
        if (next >= end) {
          setPlaying(false)
          return end
        }
        return next
      })
    }, TICK_MS)
    return () => clearInterval(id)
  }, [playing, end, speed])

  const finished = t >= end

  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center gap-3">
        <Button
          size="sm"
          onClick={() => {
            if (finished) setT(0)
            setPlaying(!playing || finished)
          }}
        >
          {finished ? (
            <Icon variant="ArrowCounterClockwiseIcon" size={14} />
          ) : null}
          {finished ? 'Replay' : playing ? 'Pause' : 'Play'}
        </Button>
        <input
          aria-label="Replay position"
          type="range"
          min={0}
          max={end}
          step={1}
          value={Math.round(t)}
          onChange={(event) => {
            setPlaying(false)
            setT(Number(event.target.value))
          }}
          className="h-1 flex-1 cursor-pointer accent-primary-600"
        />
        <Text family="mono" variant="subtext" theme="neutral">
          {formatSpan(t)} / {formatSpan(end)}
        </Text>
      </div>
      {children(t)}
    </div>
  )
}
