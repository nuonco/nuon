import { expect, test } from 'bun:test'
import { isConfigManaged } from './is-config-managed'

const cases: {
  name: string
  install: { metadata?: Record<string, string> } | null | undefined
  expected: boolean
}[] = [
  {
    name: 'git_value',
    install: { metadata: { managed_by: 'nuon/git/install-config' } },
    expected: true,
  },
  {
    name: 'cli_value',
    install: { metadata: { managed_by: 'nuon/cli/install-config' } },
    expected: true,
  },
  {
    name: 'dashboard_value',
    install: { metadata: { managed_by: 'nuon/dashboard' } },
    expected: false,
  },
  {
    name: 'empty_value',
    install: { metadata: { managed_by: '' } },
    expected: false,
  },
  {
    name: 'missing_metadata',
    install: {},
    expected: false,
  },
  {
    name: 'null_install',
    install: null,
    expected: false,
  },
]

for (const row of cases) {
  test(`isConfigManaged/${row.name}`, () => {
    expect(isConfigManaged(row.install)).toBe(row.expected)
  })
}
