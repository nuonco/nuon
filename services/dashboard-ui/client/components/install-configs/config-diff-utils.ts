import type { TDiffOperation } from '@/lib/diffs'
import { normalizeDiffOperation } from '@/lib/diffs'
import type { TConfigDiffKey, TConfigDiffNode } from '@/types'

export interface IConfigDiffChange {
  path: string
  key: string
  op: TConfigDiffKey['op']
  diff: string
  before?: string
  after?: string
}

export interface IConfigDiffSection {
  id: string
  title: string
  description?: string
  operation: TDiffOperation
  before: string
  after: string
}

export function collectChangedLeaves(
  node: TConfigDiffNode | null | undefined,
  prefix = ''
): IConfigDiffChange[] {
  if (!node) return []

  const path = prefix ? `${prefix}.${node.key}` : node.key

  if (node.diff) {
    if (node.diff.op === 'noop' || node.diff.op === '') return []
    return [
      {
        path,
        key: node.key,
        op: node.diff.op,
        diff: node.diff.diff,
        before: node.diff.before,
        after: node.diff.after,
      },
    ]
  }

  if (node.children) {
    return node.children
      .filter(Boolean)
      .flatMap((child) => collectChangedLeaves(child, path))
  }

  return []
}

export function getDiffSummary(node: TConfigDiffNode): {
  added: number
  changed: number
  removed: number
} {
  const leaves = collectChangedLeaves(node)
  return {
    added: leaves.filter((l) => l.op === 'add').length,
    changed: leaves.filter((l) => l.op === 'change').length,
    removed: leaves.filter((l) => l.op === 'remove').length,
  }
}

function resolveChangeSides(change: IConfigDiffChange): {
  before: string
  after: string
} {
  if (change.before != null || change.after != null) {
    return { before: change.before ?? '', after: change.after ?? '' }
  }

  const quoted = /^'(.*)' -> '(.*)'$/.exec(change.diff)
  if (quoted) return { before: quoted[1] ?? '', after: quoted[2] ?? '' }

  const arrow = change.diff.indexOf(' -> ')
  if (arrow >= 0) {
    return {
      before: change.diff.slice(0, arrow),
      after: change.diff.slice(arrow + 4),
    }
  }

  if (change.op === 'add') return { before: '', after: change.diff }
  if (change.op === 'remove') return { before: change.diff, after: '' }
  return { before: '', after: change.diff }
}

function parentPath(path: string): string | undefined {
  const i = path.lastIndexOf('.')
  return i > 0 ? path.slice(0, i) : undefined
}

function isContentChange(change: IConfigDiffChange): boolean {
  if (change.before != null || change.after != null) return true
  const sides = resolveChangeSides(change)
  return sides.before.includes('\n') || sides.after.includes('\n')
}

export function configDiffToSections(
  node: TConfigDiffNode | null | undefined
): IConfigDiffSection[] {
  const leaves = collectChangedLeaves(node)
  if (!leaves.length) return []

  const groups = new Map<string, IConfigDiffChange[]>()
  for (const leaf of leaves) {
    const group = parentPath(leaf.path) ?? leaf.path
    const list = groups.get(group)
    if (list) list.push(leaf)
    else groups.set(group, [leaf])
  }

  return [...groups.entries()].map(([group, changes]) => {
    const ops = new Set(changes.map((c) => c.op))
    const operation =
      (ops.size === 1
        ? normalizeDiffOperation([...ops][0] ?? 'change')
        : 'update') ?? 'update'

    const only = changes[0]
    if (changes.length === 1 && only && isContentChange(only)) {
      const sides = resolveChangeSides(only)
      return {
        id: group,
        title: only.key,
        description: parentPath(only.path),
        operation,
        before: sides.before,
        after: sides.after,
      }
    }

    const beforeLines: string[] = []
    const afterLines: string[] = []
    for (const change of changes) {
      const sides = resolveChangeSides(change)
      if (sides.before) {
        beforeLines.push(`${change.key} = ${formatToml(sides.before)}`)
      }
      if (sides.after) {
        afterLines.push(`${change.key} = ${formatToml(sides.after)}`)
      }
    }

    return {
      id: group,
      title: group.split('.').at(-1) ?? group,
      description: parentPath(group),
      operation,
      before: beforeLines.join('\n'),
      after: afterLines.join('\n'),
    }
  })
}

function formatToml(value: string): string {
  if (value === 'true' || value === 'false' || /^-?\d+(\.\d+)?$/.test(value)) {
    return value
  }
  return JSON.stringify(value)
}
