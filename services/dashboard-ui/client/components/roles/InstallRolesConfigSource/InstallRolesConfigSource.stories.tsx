export default {
  title: 'Features / Roles / Config source',
}

import { useState } from 'react'
import type { TInstallRolesConfigSource } from '@/lib/ctl-api/installs/get-latest-install-roles'
import { InstallRolesConfigSource } from './InstallRolesConfigSource'

export const ActiveConfig = () => {
  const [value, setValue] = useState<TInstallRolesConfigSource>('active')
  return (
    <div className="p-4">
      <InstallRolesConfigSource value={value} onChange={setValue} />
    </div>
  )
}

export const AppliedStack = () => {
  const [value, setValue] = useState<TInstallRolesConfigSource>('applied_stack')
  return (
    <div className="p-4">
      <InstallRolesConfigSource value={value} onChange={setValue} />
    </div>
  )
}
