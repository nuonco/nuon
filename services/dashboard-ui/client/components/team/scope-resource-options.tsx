import { Text } from '@/components/common/Text'
import type { SelectOption } from '@/components/common/form/Select'
import type { TApp, TInstall } from '@/types'

export function scopeResourceOptions(
  kind: 'app' | 'install' | 'org',
  apps?: TApp[],
  installs?: TInstall[]
): SelectOption[] {
  if (kind === 'org') return []
  if (kind === 'app') {
    return [
      { value: '*', label: 'All apps · current and future' },
      ...(apps ?? []).map((app) => ({
        value: app.id ?? '',
        label: app.name ?? app.id ?? '',
        detail: (
          <Text family="mono" variant="subtext">
            {app.id}
          </Text>
        ),
        searchText: app.id,
      })),
    ]
  }
  return [
    { value: '*', label: 'All installs · current and future' },
    ...(installs ?? []).map((install) => ({
      value: install.id ?? '',
      label: `${install.app?.name || install.app_id} / ${install.name || install.id}`,
      content: (
        <Text family="mono">
          {install.app?.name || install.app_id} / {install.name || install.id}
        </Text>
      ),
      detail: (
        <Text family="mono" variant="subtext">
          {install.id}
        </Text>
      ),
      searchText: `${install.id} ${install.app_id}`,
    })),
  ]
}
