import { api } from '@/lib/api'
import type { TRoleDefinitionView } from '@/types'

export const listRoleDefinitions = ({ orgId }: { orgId: string }) =>
  api<TRoleDefinitionView[]>({
    path: 'role-definitions',
    orgId,
  })
