import { z } from 'zod'

export const createApiTokenSchema = z.object({
  name: z.string().trim().min(1, 'Name is required'),
  roleId: z.string().min(1, 'Select a role'),
  scopeKind: z.enum(['org', 'app', 'install']),
  scopeId: z.string().min(1, 'Select where this role applies'),
  duration: z.string().min(1, 'Select an expiry'),
})

export type CreateApiTokenValues = z.infer<typeof createApiTokenSchema>
