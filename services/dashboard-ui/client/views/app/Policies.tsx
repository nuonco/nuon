import { PoliciesTable } from '@/components/policies/PoliciesTable'
import { PageTitle } from '@/components/navigation/PageTitle'
import { useApp } from '@/hooks/use-app'

export const Policies = () => {
  const { app } = useApp()

  return (
    <div className="flex flex-auto">
      <PageTitle segments={['Policies', app?.name]} />
      <PoliciesTable />
    </div>
  )
}
