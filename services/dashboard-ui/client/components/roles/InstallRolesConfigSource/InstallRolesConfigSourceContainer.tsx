import { useSearchParams } from 'react-router'
import { useReplaceSearchParams } from '@/hooks/use-replace-search-params'
import type { TInstallRolesConfigSource } from '@/lib/ctl-api/installs/get-latest-install-roles'
import { InstallRolesConfigSource } from './InstallRolesConfigSource'

export const InstallRolesConfigSourceContainer = () => {
  const [searchParams] = useSearchParams()
  const replaceSearchParams = useReplaceSearchParams()
  const value: TInstallRolesConfigSource =
    searchParams.get('config_source') === 'applied_stack'
      ? 'applied_stack'
      : 'active'

  const onChange = (next: TInstallRolesConfigSource) => {
    replaceSearchParams((params) => {
      if (next === 'active') params.delete('config_source')
      else params.set('config_source', next)
      params.delete('offset')
    })
  }

  return <InstallRolesConfigSource value={value} onChange={onChange} />
}
