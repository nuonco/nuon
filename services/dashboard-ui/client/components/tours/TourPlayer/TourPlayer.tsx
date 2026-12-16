import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
} from 'react'
import { createPortal } from 'react-dom'
import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { KbdShortcut } from '@/components/common/Kbd'
import { Text } from '@/components/common/Text'
import {
  resolveAnchor,
  stepsForRole,
  type TTour,
  type TTourCloseMethod,
  type TTourCloseReason,
  type TTourPlayerEvent,
  type TTourRole,
  type TTourStep,
} from '@/lib/tours'
import { cn } from '@/utils/classnames'

export interface ITourPlayer {
  tour: TTour
  role: TTourRole
  isOpen: boolean
  onClose: (reason: TTourCloseReason, method: TTourCloseMethod) => void
  onEvent?: (event: TTourPlayerEvent) => void
}

type TRect = { top: number; left: number; width: number; height: number }

const CUTOUT_PADDING = 6
const GAP = 12
const MARGIN = 12
const RESOLVE_FRAMES = 120

const isMac = () =>
  typeof navigator !== 'undefined' &&
  /Mac|iPhone|iPad|iPod/.test(navigator.userAgent)

const padRect = (rect: DOMRect): TRect => {
  const inset = 4
  const top = Math.max(inset, rect.top - CUTOUT_PADDING)
  const left = Math.max(inset, rect.left - CUTOUT_PADDING)
  const bottom = Math.min(
    window.innerHeight - inset,
    rect.bottom + CUTOUT_PADDING
  )
  const right = Math.min(window.innerWidth - inset, rect.right + CUTOUT_PADDING)
  return {
    top,
    left,
    width: Math.max(0, right - left),
    height: Math.max(0, bottom - top),
  }
}

const placePopover = (
  target: TRect | null,
  popover: { width: number; height: number },
  placement: TTourStep['placement']
) => {
  const vw = window.innerWidth
  const vh = window.innerHeight

  if (!target) {
    return {
      top: (vh - popover.height) / 2,
      left: (vw - popover.width) / 2,
    }
  }

  const fits = {
    top: target.top - GAP - popover.height >= MARGIN,
    bottom: target.top + target.height + GAP + popover.height <= vh - MARGIN,
    left: target.left - GAP - popover.width >= MARGIN,
    right: target.left + target.width + GAP + popover.width <= vw - MARGIN,
  }
  const opposite = {
    top: 'bottom',
    bottom: 'top',
    left: 'right',
    right: 'left',
  } as const
  const side = fits[placement]
    ? placement
    : fits[opposite[placement]]
      ? opposite[placement]
      : ((['bottom', 'right', 'top', 'left'] as const).find((s) => fits[s]) ??
        'bottom')

  let top = 0
  let left = 0
  if (side === 'top' || side === 'bottom') {
    top =
      side === 'top'
        ? target.top - GAP - popover.height
        : target.top + target.height + GAP
    left = target.left + target.width / 2 - popover.width / 2
  } else {
    left =
      side === 'left'
        ? target.left - GAP - popover.width
        : target.left + target.width + GAP
    top = target.top + target.height / 2 - popover.height / 2
  }

  return {
    top: Math.min(Math.max(MARGIN, top), vh - popover.height - MARGIN),
    left: Math.min(Math.max(MARGIN, left), vw - popover.width - MARGIN),
  }
}

const scrollTargetIntoView = (el: Element) => {
  const hidden: { node: Element; top: number; left: number }[] = []
  for (let node = el.parentElement; node; node = node.parentElement) {
    const { overflowX, overflowY } = getComputedStyle(node)
    if (overflowX === 'hidden' || overflowY === 'hidden') {
      hidden.push({ node, top: node.scrollTop, left: node.scrollLeft })
    }
  }
  el.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  hidden.forEach(({ node, top, left }) => {
    node.scrollTop = top
    node.scrollLeft = left
  })
}

const StepShortcut = ({ shortcut }: { shortcut: string }) => {
  const mod = useMemo(() => (isMac() ? '⌘' : 'Ctrl'), [])
  const isChord = shortcut.includes('mod')
  return (
    <span className="flex items-center gap-2">
      <Text variant="label" theme="neutral">
        Shortcut
      </Text>
      <KbdShortcut
        size="sm"
        separator={isChord ? 'plus' : 'then'}
        shortcut={shortcut.replace('mod', mod)}
      />
    </span>
  )
}

export const TourPlayer = ({
  tour,
  role,
  isOpen,
  onClose,
  onEvent,
}: ITourPlayer) => {
  const steps = useMemo(() => stepsForRole(tour, role), [tour, role])
  const [index, setIndex] = useState(0)
  const [direction, setDirection] = useState<1 | -1>(1)
  const [target, setTarget] = useState<Element | null>(null)
  const [rect, setRect] = useState<TRect | null>(null)
  const [position, setPosition] = useState<{
    top: number
    left: number
  } | null>(null)
  const popoverRef = useRef<HTMLDivElement>(null)
  const nextRef = useRef<HTMLButtonElement>(null)
  const onCloseRef = useRef(onClose)
  onCloseRef.current = onClose
  const onEventRef = useRef(onEvent)
  onEventRef.current = onEvent
  const viewedRef = useRef<number | null>(null)

  const step = steps[index]
  const isLast = index === steps.length - 1

  useEffect(() => {
    if (isOpen) {
      viewedRef.current = null
      setIndex(0)
      setDirection(1)
    }
  }, [isOpen, tour.id])

  const next = useCallback(() => {
    if (isLast) {
      onCloseRef.current('completed', 'finish')
      return
    }
    setDirection(1)
    setIndex((i) => i + 1)
  }, [isLast])

  const back = useCallback(() => {
    if (index === 0) return
    onEventRef.current?.({
      type: 'step_back',
      stepIndex: index,
      stepCount: steps.length,
      stepTarget: steps[index]?.target,
    })
    setDirection(-1)
    setIndex((i) => i - 1)
  }, [index, steps])

  const dismiss = useCallback(
    (method: TTourCloseMethod) => onCloseRef.current('dismissed', method),
    []
  )

  useEffect(() => {
    if (!isOpen || !step) return
    setTarget(null)
    setRect(null)

    const reportView = () => {
      if (viewedRef.current === index) return
      viewedRef.current = index
      onEventRef.current?.({
        type: 'step_view',
        stepIndex: index,
        stepCount: steps.length,
        stepTarget: step.target,
      })
    }

    if (!step.target) {
      reportView()
      return
    }

    let frame = 0
    let raf = 0
    const find = () => {
      const el = resolveAnchor(step.target)
      if (el) {
        scrollTargetIntoView(el)
        setTarget(el)
        reportView()
        return
      }
      frame += 1
      if (frame < RESOLVE_FRAMES) {
        raf = requestAnimationFrame(find)
        return
      }
      onEventRef.current?.({
        type: 'step_skip',
        reason: 'target_missing',
        stepIndex: index,
        stepCount: steps.length,
        stepTarget: step.target,
      })
      const skipTo = index + direction
      if (skipTo < 0 || skipTo >= steps.length) {
        if (direction === 1) onCloseRef.current('completed', 'no_steps_left')
        return
      }
      setIndex(skipTo)
    }
    find()
    return () => cancelAnimationFrame(raf)
  }, [isOpen, step, index, direction, steps.length])

  useEffect(() => {
    if (!target) return
    const measure = () => setRect(padRect(target.getBoundingClientRect()))
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(target)
    window.addEventListener('resize', measure)
    window.addEventListener('scroll', measure, true)
    return () => {
      observer.disconnect()
      window.removeEventListener('resize', measure)
      window.removeEventListener('scroll', measure, true)
    }
  }, [target])

  useLayoutEffect(() => {
    if (!isOpen || !step || !popoverRef.current) return
    if (step.target && !rect) return
    const { width, height } = popoverRef.current.getBoundingClientRect()
    setPosition(placePopover(rect, { width, height }, step.placement))
  }, [isOpen, step, rect])

  useEffect(() => {
    if (position) nextRef.current?.focus({ preventScroll: true })
  }, [position, index])

  useEffect(() => {
    if (!isOpen) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        dismiss('escape')
      } else if (e.key === 'ArrowRight') {
        e.preventDefault()
        next()
      } else if (e.key === 'ArrowLeft') {
        e.preventDefault()
        back()
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [isOpen, next, back, dismiss])

  if (!isOpen || !step) return null

  const cutout: CSSProperties = rect
    ? { top: rect.top, left: rect.left, width: rect.width, height: rect.height }
    : {
        top: window.innerHeight / 2,
        left: window.innerWidth / 2,
        width: 0,
        height: 0,
      }

  return createPortal(
    <>
      <div className="fixed inset-0 z-[9990]" aria-hidden="true" />
      <div
        aria-hidden="true"
        className={cn(
          'pointer-events-none fixed z-[9991] rounded-lg',
          'shadow-[0_0_0_9999px_rgb(0_0_0/0.45)] dark:shadow-[0_0_0_9999px_rgb(0_0_0/0.65)]',
          'transition-[top,left,width,height] duration-fast ease-cubic motion-reduce:transition-none',
          { 'outline-2 outline-primary-500': !!rect }
        )}
        style={cutout}
      />
      <div
        ref={popoverRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby="tour-step-title"
        aria-describedby="tour-step-body"
        className={cn(
          'fixed z-[9992] w-80 flex flex-col gap-4 p-4 rounded-lg border bg-background',
          'shadow-[0px_1px_2px_0px_rgba(0,0,0,0.08),0px_10px_32px_0px_rgba(0,0,0,0.08)]',
          'transition-[top,left,opacity] duration-fast ease-cubic motion-reduce:transition-none',
          { 'opacity-0': !position }
        )}
        style={position ?? { top: 0, left: 0 }}
      >
        <div className="flex items-center justify-between">
          <Text variant="label" theme="neutral">
            {index + 1} of {steps.length}
          </Text>
          <Button
            variant="ghost"
            size="sm"
            aria-label="Exit tour"
            className="!px-1"
            onClick={() => dismiss('close_button')}
          >
            <Icon variant="XIcon" size={14} />
          </Button>
        </div>

        <div className="flex flex-col gap-1.5">
          <Text id="tour-step-title" variant="base" weight="strong">
            {step.title}
          </Text>
          <Text id="tour-step-body" variant="body" theme="neutral">
            {step.body}
          </Text>
          {step.shortcut ? (
            <div className="pt-1">
              <StepShortcut shortcut={step.shortcut} />
            </div>
          ) : null}
        </div>

        <div className="flex items-center justify-between gap-3">
          <div className="flex items-center gap-1" aria-hidden="true">
            {steps.map((s, i) => (
              <span
                key={`${s.title}-${i}`}
                className={cn(
                  'h-1.5 rounded-full transition-all duration-fast',
                  {
                    'w-4 bg-primary-600': i === index,
                    'w-1.5 bg-cool-grey-500/40': i !== index,
                  }
                )}
              />
            ))}
          </div>
          <div className="flex items-center gap-2">
            {index > 0 ? (
              <Button variant="secondary" size="sm" onClick={back}>
                Back
              </Button>
            ) : null}
            <Button ref={nextRef} variant="primary" size="sm" onClick={next}>
              {isLast ? 'Finish' : 'Next'}
            </Button>
          </div>
        </div>
      </div>
    </>,
    document.body
  )
}
