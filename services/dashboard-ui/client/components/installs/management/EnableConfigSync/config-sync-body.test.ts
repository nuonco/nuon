import { expect, test } from 'bun:test'
import {
  cliManagedInstall,
  dashboardNoneInstall,
  dashboardPreviousInstall,
  gitManagedInstall,
} from './managed-by-fixtures'
import {
  buildDisableConfigSyncBody,
  buildEnableConfigSyncBody,
} from './config-sync-body'

const disableCases = [
  {
    name: 'disable_from_git',
    install: gitManagedInstall,
    expected: {
      metadata: {
        managed_by: 'nuon/dashboard',
        previous_managed_by: 'nuon/git/install-config',
      },
    },
  },
  {
    name: 'disable_from_cli',
    install: cliManagedInstall,
    expected: {
      metadata: {
        managed_by: 'nuon/dashboard',
        previous_managed_by: 'nuon/cli/install-config',
      },
    },
  },
]

const enableCases = [
  {
    name: 'enable_restores_previous',
    install: dashboardPreviousInstall,
    expected: {
      metadata: {
        managed_by: 'nuon/git/install-config',
        previous_managed_by: '',
      },
    },
  },
  {
    name: 'enable_none_saved_with_app_branch_uses_git',
    install: { ...dashboardNoneInstall, app_branch_id: 'abr_acme_main' },
    expected: {
      metadata: {
        managed_by: 'nuon/git/install-config',
        previous_managed_by: '',
      },
    },
  },
  {
    name: 'enable_none_saved_without_app_branch_uses_cli',
    install: dashboardNoneInstall,
    expected: {
      metadata: {
        managed_by: 'nuon/cli/install-config',
        previous_managed_by: '',
      },
    },
  },
]

for (const row of disableCases) {
  test(`buildDisableConfigSyncBody/${row.name}`, () => {
    expect(buildDisableConfigSyncBody(row.install)).toEqual(row.expected)
  })
}

for (const row of enableCases) {
  test(`buildEnableConfigSyncBody/${row.name}`, () => {
    expect(buildEnableConfigSyncBody(row.install)).toEqual(row.expected)
  })
}
