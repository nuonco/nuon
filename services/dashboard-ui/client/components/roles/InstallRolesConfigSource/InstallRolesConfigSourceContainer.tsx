import { useSearchParams } from 'react-router'
import type { TInstallRolesConfigSource } from '@/lib/ctl-api/installs/get-latest-install-roles'
import { InstallRolesConfigSource } from './InstallRolesConfigSource'

export const InstallRolesConfigSourceContainer = () => {
  const [searchParams, setSearchParams] = useSearchParams()
  const value: TInstallRolesConfigSource =
    searchParams.get('config_source') === 'applied_stack'
      ? 'applied_stack'
      : 'active'

  const onChange = (next: TInstallRolesConfigSource) => {
    setSearchParams(
      (current) => {
        const params = new URLSearchParams(current)
        if (next === 'active') params.delete('config_source')
        else params.set('config_source', next)
        params.delete('offset')
        return params
      },
      { replace: true }
    )
  }

  return <InstallRolesConfigSource value={value} onChange={onChange} />
}
