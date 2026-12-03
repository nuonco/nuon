interface IPartitionable {
  kind?: string
  component_type?: string
  component_id?: string
}

const rowKind = (row: IPartitionable) => {
  if (row.kind === 'stack' || row.component_type === 'stack') return 'stack'
  if (
    row.kind === 'sandbox' ||
    row.component_type === 'sandbox' ||
    row.component_id === 'sandbox'
  )
    return 'sandbox'
  return 'component'
}

export const partitionBuildRows = <T extends IPartitionable>(rows: T[]) => ({
  stack: rows.find((row) => rowKind(row) === 'stack'),
  sandbox: rows.find((row) => rowKind(row) === 'sandbox'),
  components: rows.filter((row) => rowKind(row) === 'component'),
})

const RANK = { stack: 0, sandbox: 1, component: 2 } as const

export const orderBuildRows = <T extends IPartitionable>(rows: T[]) =>
  [...rows].sort((a, b) => RANK[rowKind(a)] - RANK[rowKind(b)])
