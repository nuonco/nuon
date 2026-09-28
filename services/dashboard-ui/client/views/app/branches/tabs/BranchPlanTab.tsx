import { useEffect } from 'react'
import { useNavigate } from 'react-router'
import { useNewAppIA } from '@/hooks/use-new-app-ia'
import { BranchDetail } from '../BranchDetail'

export const BranchPlanTab = () => {
  const hasNewAppIA = useNewAppIA()
  const navigate = useNavigate()

  useEffect(() => {
    if (!hasNewAppIA) return
    navigate('../settings', { replace: true })
  }, [hasNewAppIA, navigate])

  if (hasNewAppIA) return null

  return <BranchDetail />
}
