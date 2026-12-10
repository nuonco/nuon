import { z } from 'zod'

export const inviteUserSchema = z.object({
  email: z.string().trim().email('Enter a valid email address'),
  roleId: z.string().min(1, 'Select a role'),
  scopeKind: z.enum(['org', 'app', 'install']),
  scopeId: z.string().min(1, 'Select where this role applies'),
})

export type InviteUserValues = z.infer<typeof inviteUserSchema>
