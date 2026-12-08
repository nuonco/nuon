import type { IConfigComponent } from './AppConfigRows'

export const acmeComponents: IConfigComponent[] = [
  {
    id: 'network',
    name: 'network',
    type: 'terraform_module',
    source: 'acme/terraform-vpc',
    needs: [],
    version: 4,
  },
  {
    id: 'api-image',
    name: 'api-image',
    type: 'external_image',
    source: 'registry.example.com/acme/api',
    needs: [],
    version: 9,
  },
  {
    id: 'database',
    name: 'database',
    type: 'terraform_module',
    source: 'acme/terraform-postgres',
    needs: ['network'],
    version: 6,
  },
  {
    id: 'cache',
    name: 'cache',
    type: 'terraform_module',
    source: 'acme/terraform-redis',
    needs: ['network'],
    version: 3,
  },
  {
    id: 'queue',
    name: 'queue',
    type: 'terraform_module',
    source: 'acme/terraform-queue',
    needs: ['network'],
    version: 2,
  },
  {
    id: 'migrations',
    name: 'migrations',
    type: 'helm_chart',
    source: 'acme/jobs/migrate',
    needs: ['database', 'api-image'],
    version: 5,
  },
  {
    id: 'api',
    name: 'api',
    type: 'helm_chart',
    source: 'acme/charts/api',
    needs: ['migrations', 'cache'],
    version: 12,
  },
  {
    id: 'worker',
    name: 'worker',
    type: 'helm_chart',
    source: 'acme/charts/worker',
    needs: ['api-image', 'queue'],
    version: 7,
  },
  {
    id: 'ingress',
    name: 'ingress',
    type: 'kubernetes_manifest',
    source: 'acme/manifests/ingress',
    needs: ['api'],
    version: 3,
  },
  {
    id: 'dashboard',
    name: 'dashboard',
    type: 'helm_chart',
    source: 'acme/charts/dashboard',
    needs: ['api'],
    version: 8,
  },
]

const INSTALL_STATES: Record<
  string,
  Pick<IConfigComponent, 'installState' | 'deployed'>
> = {
  network: { installState: 'in-sync', deployed: '12 days ago' },
  'api-image': { installState: 'in-sync', deployed: '2 hours ago' },
  database: { installState: 'drifted', deployed: '12 days ago' },
  cache: { installState: 'in-sync', deployed: '12 days ago' },
  queue: { installState: 'in-sync', deployed: '12 days ago' },
  migrations: { installState: 'in-sync', deployed: '2 hours ago' },
  api: { installState: 'deploying', deployed: '3 days ago' },
  worker: { installState: 'in-sync', deployed: '3 days ago' },
  ingress: { installState: 'disabled' },
  dashboard: { installState: 'failed', deployed: '3 days ago' },
}

export const acmeInstallComponents: IConfigComponent[] = acmeComponents.map(
  (component) => ({ ...component, ...INSTALL_STATES[component.id] })
)
