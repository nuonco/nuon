export default {
  title: 'Features / Workflows / Details / Details section',
}

import { SurfacesProvider } from '@/providers/surfaces-provider'
import { WorkflowDetailsSection } from './WorkflowDetailsSection'

const mockWorkflow = {
  id: 'wf-123',
  type: 'deploy',
  name: 'Deploy workflow',
  created_at: new Date(Date.now() - 60000).toISOString(),
  created_by: { email: 'user@example.com' },
  metadata: {},
} as any

const serviceAccountWorkflow = {
  ...mockWorkflow,
  created_by: {
    name: 'test',
    email: 'accobohpihwlqumrygm9ix39l1@serviceaccount.nuon.co',
    account_type: 'service',
  },
} as any

const mockInstall = {
  app_id: 'app-123',
  app: { name: 'My App' },
} as any

export const Default = () => (
  <SurfacesProvider>
    <div className="max-w-2xl p-4">
      <WorkflowDetailsSection
        workflow={mockWorkflow}
        orgId="org-123"
        install={mockInstall}
      />
    </div>
  </SurfacesProvider>
)

export const WithoutInstall = () => (
  <SurfacesProvider>
    <div className="max-w-2xl p-4">
      <WorkflowDetailsSection workflow={mockWorkflow} orgId="org-123" />
    </div>
  </SurfacesProvider>
)

export const WithChangedInputs = () => (
  <SurfacesProvider>
    <div className="max-w-2xl p-4">
      <WorkflowDetailsSection
        workflow={{
          ...mockWorkflow,
          type: 'input_update',
          metadata: {
            changed_input_values: JSON.stringify({
              region: { old: 'us-east-1', new: 'us-west-2' },
              instance_type: { old: 't3.small', new: 't3.medium' },
            }),
          },
        }}
        orgId="org-123"
        install={mockInstall}
      />
    </div>
  </SurfacesProvider>
)

const helmValues = `nodepools:
  - name: temporal
    public: false
    instance_types:
      - c6a.xlarge
    limits:
      cpu: 100
      memory: "200Gi"
`

const terraformVars = `region             = "us-east-1"
instance_count     = 3
instance_type      = "t3.large"
enable_nat_gateway = true
`

export const WithHelmAndTerraformInputs = () => (
  <SurfacesProvider>
    <div className="max-w-5xl p-4">
      <WorkflowDetailsSection
        workflow={{
          ...mockWorkflow,
          type: 'input_update',
          metadata: {
            changed_input_values: JSON.stringify({
              region: { old: 'us-east-1', new: 'us-west-2' },
              nuon_component_override_v1_helm_values_77686f616d69: {
                old: helmValues,
                new: helmValues.replace('cpu: 100', 'cpu: 200'),
              },
              nuon_component_override_v1_tf_vars_6365727469666963617465: {
                old: terraformVars,
                new: terraformVars.replace(
                  'instance_count     = 3',
                  'instance_count     = 5'
                ),
              },
            }),
          },
        }}
        orgId="org-123"
        install={mockInstall}
      />
    </div>
  </SurfacesProvider>
)

export const ServiceAccount = () => (
  <SurfacesProvider>
    <div className="max-w-2xl p-4">
      <WorkflowDetailsSection
        workflow={serviceAccountWorkflow}
        orgId="org-123"
        install={mockInstall}
      />
    </div>
  </SurfacesProvider>
)
