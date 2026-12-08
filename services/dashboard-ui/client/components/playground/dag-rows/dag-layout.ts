export interface IDagLayoutNode {
  id: string
  parents: string[]
  stack?: string
  branch?: boolean
}

export interface IDagEdge {
  from: string
  to: string
  fromRow: number
  toRow: number
  fromLane: number
  toLane: number
}

export interface IDagLayout {
  lanes: number
  rowOf: Record<string, number>
  laneOf: Record<string, number>
  edges: IDagEdge[]
}

export const layoutDag = (nodes: IDagLayoutNode[]): IDagLayout => {
  const rowOf: Record<string, number> = {}
  nodes.forEach((node, row) => {
    rowOf[node.id] = row
  })

  const lastChildRow: Record<string, number> = {}
  nodes.forEach((node, row) => {
    for (const parent of node.parents) {
      if (rowOf[parent] === undefined || rowOf[parent] >= row) {
        throw new Error(`"${node.id}" must come after its parent "${parent}"`)
      }
      lastChildRow[parent] = Math.max(lastChildRow[parent] ?? -1, row)
    }
  })

  const laneOf: Record<string, number> = {}
  const reservedUntil: Record<number, number> = {}
  const stackLane: Record<string, number> = {}
  let lanes = 1

  nodes.forEach((node, row) => {
    const free = (lane: number) => (reservedUntil[lane] ?? -1) < row
    const inheritable = node.parents
      .map((parent) => laneOf[parent])
      .filter((lane) => (reservedUntil[lane] ?? -1) <= row)

    let lane = node.stack === undefined ? undefined : stackLane[node.stack]
    if (lane === undefined) {
      lane = node.branch
        ? Math.max(...node.parents.map((parent) => laneOf[parent]))
        : 0
      while (!free(lane) && !inheritable.includes(lane)) lane += 1
      if (node.stack !== undefined) stackLane[node.stack] = lane
    }

    laneOf[node.id] = lane
    reservedUntil[lane] = Math.max(
      node.stack === undefined ? -1 : (reservedUntil[lane] ?? -1),
      lastChildRow[node.id] ?? row
    )
    lanes = Math.max(lanes, lane + 1)
  })

  const edges = nodes.flatMap((node) =>
    node.parents.map((parent) => ({
      from: parent,
      to: node.id,
      fromRow: rowOf[parent],
      toRow: rowOf[node.id],
      fromLane: laneOf[parent],
      toLane: laneOf[node.id],
    }))
  )

  return { lanes, rowOf, laneOf, edges }
}
