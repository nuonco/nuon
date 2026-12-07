import { expect, test } from 'bun:test'
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { TOUR_ROLES, stepsForRole, validateTour } from '@/lib/tours'
import { TOURS } from '.'

const files = readdirSync(import.meta.dir).filter((f) => f.endsWith('.json'))

test.each(files)('%s is a valid tour', (file) => {
  const json = JSON.parse(readFileSync(join(import.meta.dir, file), 'utf8'))
  expect(validateTour(json).errors).toStrictEqual([])
  expect(`${json.id}.json`).toBe(file)
})

test('every tour file is registered in TOURS', () => {
  expect(TOURS.map((tour) => `${tour.id}.json`).sort()).toStrictEqual(
    [...files].sort()
  )
})

test('tour ids are unique', () => {
  const ids = TOURS.map((tour) => tour.id)
  expect(new Set(ids).size).toBe(ids.length)
})

test.each(TOURS.map((tour) => [tour.id, tour] as const))(
  '%s has steps for at least one role',
  (_id, tour) => {
    expect(TOUR_ROLES.some((role) => stepsForRole(tour, role).length)).toBe(
      true
    )
  }
)
