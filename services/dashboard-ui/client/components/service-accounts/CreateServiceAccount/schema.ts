import { z } from 'zod'

export const createServiceAccountSchema = z.object({
  name: z.string().trim().min(1, 'Name is required'),
  roleId: z.string().min(1, 'Select a role'),
  scopeKind: z.enum(['org', 'app', 'install']),
  scopeId: z.string().min(1, 'Select where this role applies'),
})

export type CreateServiceAccountValues = z.infer<
  typeof createServiceAccountSchema
>
