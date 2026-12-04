import { useNavigate, useSearchParams } from 'react-router'
import { useState, useEffect, useRef } from 'react'
import { SearchInput } from './SearchInput'

interface IDebouncedSearchInput {
  searchParamKey?: string
  offsetParamKey?: string
  placeholder?: string
  debounceMs?: number
  className?: string
  labelClassName?: string
}

export const DebouncedSearchInput = ({
  searchParamKey = 'q',
  offsetParamKey = 'offset',
  placeholder = 'Search…',
  debounceMs = 300,
  className,
  labelClassName,
}: IDebouncedSearchInput) => {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const [value, setValue] = useState(searchParams.get(searchParamKey) ?? '')
  const debounceRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const isMounted = useRef(false)

  useEffect(() => {
    if (!isMounted.current) {
      isMounted.current = true
      return
    }
    if (debounceRef.current) clearTimeout(debounceRef.current)
    debounceRef.current = setTimeout(() => {
      const params = new URLSearchParams(window.location.search)
      const search = value.trim()
      if (search) {
        params.set(searchParamKey, search)
      } else {
        params.delete(searchParamKey)
      }
      params.delete(offsetParamKey)
      const query = params.toString()
      navigate(`${window.location.pathname}${query ? `?${query}` : ''}`, { replace: true })
    }, debounceMs)

    return () => {
      if (debounceRef.current) clearTimeout(debounceRef.current)
    }
  }, [value, debounceMs, navigate, searchParamKey, offsetParamKey])

  return (
    <SearchInput
      className={className}
      labelClassName={labelClassName}
      placeholder={placeholder}
      value={value}
      onChange={setValue}
    />
  )
}
