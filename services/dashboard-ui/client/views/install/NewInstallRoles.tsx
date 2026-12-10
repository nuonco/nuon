import { SectionHeader } from '@/components/layout/SectionHeader'
import { PageTitle } from '@/components/navigation/PageTitle'
import { InstallRolesConfigSource } from '@/components/roles/InstallRolesConfigSource'
import { InstallRolesTable } from '@/components/roles/InstallRolesTable'
import { useInstall } from '@/hooks/use-install'

export const NewInstallRoles = () => {
  const { install } = useInstall()

  return (
    <div className="flex flex-col gap-4">
      <PageTitle segments={['Roles', install?.name]} />
      <SectionHeader
        title="Install roles"
        description="The roles and identities your install uses to access the customer's cloud account."
        actions={<InstallRolesConfigSource />}
      />
      <InstallRolesTable />
    </div>
  )
}
