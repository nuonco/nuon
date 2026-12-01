export default {
  title: 'Features / Installs / Components / Drifted banner',
}

import { DriftedBanner } from './DriftedBanner'

const mockDrifted = {
  resource_type: 'install_component',
  drift_check_workflow_id: 'wf-1',
} as any

export const Deploy = () => (
  <DriftedBanner
    drifted={mockDrifted}
    orgId="org-1"
    installId="install-1"
  />
)

export const Sandbox = () => (
  <DriftedBanner
    drifted={{ ...mockDrifted, resource_type: 'install_sandbox' }}
    orgId="org-1"
    installId="install-1"
  />
)
