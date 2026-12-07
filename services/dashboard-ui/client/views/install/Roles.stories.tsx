export default {
  title: 'Views / Installs / Roles',
  meta: { fullBleed: true, installViews: true },
}

import { InstallView } from './InstallView'
import { viewPath } from './install-fixture'
import { rolesFixture } from './page-fixtures'

const page = (state: Parameters<typeof rolesFixture>[0], suffix = '') => (
  <InstallView
    fixture={rolesFixture(state)}
    path={viewPath(`/resources/roles${suffix}`)}
  />
)

export const Roles = () => page('populated')
export const RoleDetail = () => page('populated', '?panel=ir-provision')
export const NoNamedPolicies = () => page('no-named-policies')
export const Empty = () => page('empty')
export const Loading = () => page('loading')
