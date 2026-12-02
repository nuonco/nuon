import { useState } from 'react'
import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { LogoDark } from '@/components/common/Logo/LogoDark'
import { LogoLight } from '@/components/common/Logo/LogoLight'

export const LogoSkip = ({ skipHref, onSkip }: { skipHref?: string | null; onSkip?: () => void }) => {
  const [revealed, setRevealed] = useState(false)

  return (
    <div className="flex flex-col items-start gap-1">
      <button
        type="button"
        aria-expanded={revealed}
        onClick={() => setRevealed((prev) => !prev)}
        className="cursor-pointer rounded-md focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary-400/80"
      >
        <span className="sr-only">Nuon</span>
        <LogoLight className="block dark:hidden" />
        <LogoDark className="hidden dark:block" />
      </button>
      {!revealed ? null : onSkip ? (
        <Button variant="ghost" size="sm" onClick={onSkip}>
          <Icon variant="SkipForwardIcon" size={14} /> Skip
        </Button>
      ) : skipHref ? (
        <Button variant="ghost" size="sm" href={skipHref}>
          <Icon variant="SkipForwardIcon" size={14} /> Skip
        </Button>
      ) : null}
    </div>
  )
}
