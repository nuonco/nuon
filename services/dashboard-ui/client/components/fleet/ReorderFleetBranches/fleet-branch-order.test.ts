import { describe, expect, test } from 'bun:test'
import { FLEET_NONE } from '@/lib'
import { mergeFleetBranchOrder } from './fleet-branch-order'

describe('mergeFleetBranchOrder', () => {
  const branches = [
    { id: 'br-main', name: 'main' },
    { id: 'br-release', name: 'release/2.x' },
    { name: 'orphan' },
  ]

  test('returns branches unchanged when order is empty', () => {
    expect(mergeFleetBranchOrder(branches, [])).toEqual(branches)
  })

  test('applies stored order and appends unknown branches at the end', () => {
    expect(
      mergeFleetBranchOrder(branches, [FLEET_NONE, 'br-release', 'br-main'])
    ).toEqual([
      { name: 'orphan' },
      { id: 'br-release', name: 'release/2.x' },
      { id: 'br-main', name: 'main' },
    ])
  })

  test('drops deleted branch ids and keeps api order for the rest', () => {
    expect(
      mergeFleetBranchOrder(branches, ['gone', 'br-release', 'also-gone'])
    ).toEqual([
      { id: 'br-release', name: 'release/2.x' },
      { id: 'br-main', name: 'main' },
      { name: 'orphan' },
    ])
  })

  test('appends newly added branches after the stored order', () => {
    const withNew = [
      ...branches,
      { id: 'br-preview', name: 'preview' },
    ]
    expect(mergeFleetBranchOrder(withNew, ['br-release', 'br-main'])).toEqual([
      { id: 'br-release', name: 'release/2.x' },
      { id: 'br-main', name: 'main' },
      { name: 'orphan' },
      { id: 'br-preview', name: 'preview' },
    ])
  })
})
