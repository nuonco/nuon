import { useLocation, useNavigate, useSearchParams } from 'react-router'
import { startTransition } from 'react'
import { usePagination } from '@/hooks/use-pagination'
import { cn } from '@/utils/classnames'
import { Button } from './Button'
import { Icon } from './Icon'

export interface IPagination {
  hasNext?: boolean
  limit?: number
  offset?: number
  param?: string
  position?: 'center' | 'left' | 'right'
}

export const Pagination = ({
  limit = 10,
  hasNext = false,
  offset = 0,
  param = 'offset',
  position = 'center',
}: IPagination) => {
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const { isPaginating, setIsPaginating } = usePagination()

  const buildPathWithOffset = (newOffset: number) => {
    const params = new URLSearchParams(searchParams.toString())
    if (newOffset === 0) {
      params.delete(param)
    } else {
      params.set(param, String(newOffset))
    }
    return `${pathname}?${params.toString()}`
  }

  const handlePageChange = (newOffset: number) => {
    setIsPaginating(true)
    startTransition(() => {
      navigate(buildPathWithOffset(newOffset))
    })
  }

  return (
    <PaginationControls
      hasNext={hasNext}
      limit={limit}
      offset={offset}
      position={position}
      disabled={isPaginating}
      onPageChange={handlePageChange}
    />
  )
}

export const PaginationControls = ({
  hasNext = false,
  limit = 10,
  offset = 0,
  position = 'center',
  disabled = false,
  onPageChange,
}: Omit<IPagination, 'param'> & {
  disabled?: boolean
  onPageChange: (offset: number) => void
}) => {
  return (
    <div
      className={cn('flex items-center gap-3', {
        'self-center': position === 'center',
        'self-end': position === 'right',
        'self-start': position === 'left',
      })}
    >
      <Button
        disabled={offset === 0 || disabled}
        onClick={() => onPageChange(Math.max(offset - limit, 0))}
        title="previous"
      >
        <Icon variant="ArrowLeftIcon" />
      </Button>

      <Button
        disabled={!hasNext || disabled}
        onClick={() => onPageChange(offset + limit)}
        title="next"
      >
        <Icon variant="ArrowRightIcon" />
      </Button>
    </div>
  )
}
