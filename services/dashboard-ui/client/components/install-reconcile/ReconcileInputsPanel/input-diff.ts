import type { TInstallInputs } from '@/types'
import { getInputDisplayName } from '@/utils/install-utils'

export type TInputDiffRow = {
  key: string
  pinned?: string
  current?: string
}

const MASK = '********'

// Sensitive values are dropped from `values` and masked as "********" in
// `redacted_values`, so a masked read means "hidden", not literally that string.
export const displayInputValue = (
  inputs: TInstallInputs | undefined,
  key: string
): string | undefined => {
  const values = inputs?.values
  if (values?.[key] != null) return String(values[key])
  const redacted = inputs?.redacted_values
  if (redacted?.[key] != null) return String(redacted[key])
  return undefined
}

// diffInputValues returns the keys where the pinned inputs a reconcile run is
// held to differ from the inputs currently saved on the install, sorted by key.
// Keys hidden on both sides are indistinguishable and treated as unchanged.
export const diffInputValues = (
  pinned: TInstallInputs | undefined,
  current: TInstallInputs | undefined
): TInputDiffRow[] => {
  if (!pinned && !current) return []
  const keys = new Set<string>()
  for (const record of [pinned, current]) {
    for (const key of Object.keys(record?.values ?? {})) keys.add(key)
    for (const key of Object.keys(record?.redacted_values ?? {})) keys.add(key)
  }
  const rows: TInputDiffRow[] = []
  for (const key of [...keys].sort()) {
    const pinnedValue = displayInputValue(pinned, key)
    const currentValue = displayInputValue(current, key)
    if (pinnedValue === MASK && currentValue === MASK) continue
    if (pinnedValue !== currentValue) {
      rows.push({ key, pinned: pinnedValue, current: currentValue })
    }
  }
  return rows
}

export function cycleInputDiff(
  names: string[],
  previous?: TInstallInputs,
  revision?: TInstallInputs
) {
  const before: string[] = []
  const after: string[] = []
  const namesOnly: string[] = []
  for (const name of names) {
    const label = getInputDisplayName(name)
    const oldValue = displayInputValue(previous, name)
    const newValue = displayInputValue(revision, name)
    if (
      !previous ||
      !revision ||
      oldValue === newValue ||
      oldValue === MASK ||
      newValue === MASK
    ) {
      namesOnly.push(label)
      continue
    }
    if (oldValue !== undefined)
      before.push(`${label} = ${JSON.stringify(oldValue)}`)
    if (newValue !== undefined)
      after.push(`${label} = ${JSON.stringify(newValue)}`)
  }
  return { before: before.join('\n'), after: after.join('\n'), namesOnly }
}
