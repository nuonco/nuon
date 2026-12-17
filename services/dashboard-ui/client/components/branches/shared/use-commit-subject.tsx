import { useLayoutEffect, useState } from 'react'

export const useCommitSubject = (message?: string) => {
  const fullMessage = message?.trim()
  const subject = fullMessage?.split('\n')[0]?.trim()
  const [element, setElement] = useState<HTMLSpanElement | null>(null)
  const [clipped, setClipped] = useState(false)

  useLayoutEffect(() => {
    if (!element) return
    const measure = () => setClipped(element.scrollWidth > element.clientWidth)
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(element)
    return () => observer.disconnect()
  }, [element, subject])

  return {
    fullMessage,
    showTooltip: !!subject && (clipped || fullMessage?.includes('\n')),
    subject: subject ? (
      <span ref={setElement} className="block min-w-0 truncate">
        {subject}
      </span>
    ) : null,
  }
}
