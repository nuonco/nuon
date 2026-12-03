import { TOUR_ANCHORS } from './tour-anchors'
import { parseTour, type TTour } from './tour-schema'

export type TTourValidation =
  | { tour: TTour; errors: [] }
  | { tour: undefined; errors: string[] }

export const validateTour = (input: unknown): TTourValidation => {
  const parsed = parseTour(input)
  if (!parsed.success) {
    return {
      tour: undefined,
      errors: parsed.error.issues.map((issue) =>
        issue.path.length
          ? `${issue.path.join('.')}: ${issue.message}`
          : issue.message
      ),
    }
  }

  const unknownAnchors = parsed.data.steps.flatMap((step, i) =>
    step.target && !TOUR_ANCHORS[step.target]
      ? [`steps.${i}.target: Unknown anchor "${step.target}"`]
      : []
  )
  if (unknownAnchors.length) return { tour: undefined, errors: unknownAnchors }

  return { tour: parsed.data, errors: [] }
}

export const validateTourJSON = (text: string): TTourValidation => {
  try {
    return validateTour(JSON.parse(text))
  } catch (error) {
    return {
      tour: undefined,
      errors: [error instanceof Error ? error.message : 'Invalid JSON'],
    }
  }
}
