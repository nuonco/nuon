import { z } from 'zod'

export const TOUR_ROLES = [
  'org_admin',
  'org_builder',
  'org_support',
  'org_read_only',
] as const

export type TTourRole = (typeof TOUR_ROLES)[number]

const roleSchema = z.enum(TOUR_ROLES)

export const tourStepSchema = z.object({
  target: z.string().min(1).optional(),
  title: z.string().min(1),
  body: z.string().min(1),
  placement: z.enum(['top', 'bottom', 'left', 'right']).default('bottom'),
  shortcut: z.string().min(1).optional(),
  roles: z.array(roleSchema).min(1).optional(),
})

export const tourSchema = z.object({
  id: z
    .string()
    .regex(/^[a-z0-9-]+$/, 'Use lowercase letters, numbers, and dashes'),
  version: z.number().int().positive(),
  name: z.string().min(1),
  description: z.string().min(1).optional(),
  audience: z
    .object({ roles: z.array(roleSchema).min(1).optional() })
    .default({}),
  trigger: z.object({
    route: z.string().startsWith('/'),
    after: z.string().min(1).optional(),
  }),
  steps: z.array(tourStepSchema).min(1),
})

export type TTour = z.infer<typeof tourSchema>
export type TTourStep = z.infer<typeof tourStepSchema>

export const parseTour = (input: unknown) => tourSchema.safeParse(input)

export const stepsForRole = (tour: TTour, role: TTourRole) =>
  tour.audience.roles && !tour.audience.roles.includes(role)
    ? []
    : tour.steps.filter((step) => !step.roles || step.roles.includes(role))
