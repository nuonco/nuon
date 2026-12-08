import { expect, test } from 'bun:test'
import { layoutDag } from './dag-layout'

test('a chain stays in one lane', () => {
  const layout = layoutDag([
    { id: 'a', parents: [] },
    { id: 'b', parents: ['a'] },
    { id: 'c', parents: ['b'] },
  ])
  expect(layout.lanes).toBe(1)
  expect(layout.laneOf).toEqual({ a: 0, b: 0, c: 0 })
})

test('a fan-out opens a lane and the join releases it', () => {
  const layout = layoutDag([
    { id: 'a', parents: [] },
    { id: 'b', parents: ['a'] },
    { id: 'c', parents: ['a'] },
    { id: 'd', parents: ['b', 'c'] },
    { id: 'e', parents: ['d'] },
  ])
  expect(layout.lanes).toBe(2)
  expect(layout.laneOf.b).toBe(1)
  expect(layout.laneOf.c).toBe(0)
  expect(layout.laneOf.d).toBe(0)
  expect(layout.laneOf.e).toBe(0)
  expect(layout.edges).toHaveLength(5)
})

test('a lane is never shared by two live nodes', () => {
  const nodes = [
    { id: 'a', parents: [] },
    { id: 'b', parents: ['a'] },
    { id: 'c', parents: ['a'] },
    { id: 'd', parents: ['a'] },
    { id: 'e', parents: ['b', 'c', 'd'] },
  ]
  const layout = layoutDag(nodes)
  const live = (row: number) =>
    nodes
      .filter((node) => {
        const start = layout.rowOf[node.id]
        const end = Math.max(
          start + 1,
          ...layout.edges
            .filter((edge) => edge.from === node.id)
            .map((edge) => edge.toRow)
        )
        return start <= row && row < end
      })
      .map((node) => layout.laneOf[node.id])
  for (let row = 0; row < nodes.length; row++) {
    const lanes = live(row)
    expect(new Set(lanes).size).toBe(lanes.length)
  }
})

test('children must follow their parents', () => {
  expect(() =>
    layoutDag([
      { id: 'b', parents: ['a'] },
      { id: 'a', parents: [] },
    ])
  ).toThrow()
})

test('a merge returns to the lowest free lane', () => {
  const layout = layoutDag([
    { id: 'deploy', parents: [] },
    { id: 'a', parents: ['deploy'] },
    { id: 'b', parents: ['deploy'] },
    { id: 'next', parents: ['a', 'b'] },
  ])
  expect(layout.laneOf.next).toBe(0)
})

test('stacked nodes share one lane until their merge', () => {
  const layout = layoutDag([
    { id: 'deploy', parents: [] },
    { id: 'a', parents: ['deploy'], stack: 'g1' },
    { id: 'b', parents: ['deploy'], stack: 'g1' },
    { id: 'c', parents: ['deploy'], stack: 'g1' },
    { id: 'next', parents: ['a', 'b', 'c'] },
    { id: 'deploy-2', parents: ['next'] },
    { id: 'd', parents: ['deploy-2'], stack: 'g2' },
    { id: 'e', parents: ['deploy-2'], stack: 'g2' },
  ])
  expect(layout.lanes).toBe(2)
  expect([layout.laneOf.a, layout.laneOf.b, layout.laneOf.c]).toEqual([1, 1, 1])
  expect(layout.laneOf.next).toBe(0)
  expect([layout.laneOf.d, layout.laneOf.e]).toEqual([1, 1])
})

test('a branch never drops back below its parent lane', () => {
  const layout = layoutDag([
    { id: 'deploy', parents: [] },
    { id: 'a', parents: ['deploy'], stack: 'g1' },
    { id: 'b', parents: ['deploy'], stack: 'g1' },
    { id: 'a1', parents: ['b'], branch: true },
    { id: 'a2', parents: ['a1'], branch: true },
    { id: 'next', parents: ['a', 'b'] },
  ])
  expect(layout.laneOf.b).toBe(1)
  expect([layout.laneOf.a1, layout.laneOf.a2]).toEqual([2, 2])
  expect(layout.laneOf.next).toBe(0)
})
