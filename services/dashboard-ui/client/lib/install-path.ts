import type { TNavLink } from '@/types'

export type TInstallHrefInput = {
  orgId?: string
  appId?: string
  installId?: string
  suffix?: string
  nested?: boolean
}

export const isNewInstallIAEnabled = (
  features?: { [key: string]: boolean } | null
) => !!features?.['new-app-ia']

export const usesReconcileHistory = (
  features?: { [key: string]: boolean } | null,
  mode?: string
) =>
  isNewInstallIAEnabled(features) &&
  !!features?.reconcile &&
  (mode === 'manual' || mode === 'continuous')

const NESTED_PAGE_SUFFIX: Record<string, string> = {
  '/roles': '/resources/roles',
  '/sandbox': '/resources/sandbox',
  '/stacks': '/resources',
}

const workflowDetailSuffix = (suffix: string) =>
  suffix.replace(
    /^\/(?:workflows|history)\/([^/?#]+)(.*)$/,
    '/deployments/$1$2'
  )

const nestedInstallSuffix = (suffix: string) => {
  const detail = workflowDetailSuffix(suffix)
  if (detail !== suffix) return detail
  const match = /^([^?#]*)(.*)$/.exec(suffix)
  if (!match) return suffix
  const mapped = NESTED_PAGE_SUFFIX[match[1]]
  return mapped ? `${mapped}${match[2]}` : suffix
}

export const installRunActivitySuffix = (
  nested: boolean,
  workflowId: string | undefined,
  fallback: string
) => {
  if (!nested) return workflowId ? `/workflows/${workflowId}` : fallback
  return workflowId
    ? `/operations?workflow=${encodeURIComponent(workflowId)}`
    : '/operations'
}

const IMAGE_COMPONENT_TYPES = new Set(['external_image'])

export type TInstallStatusPage =
  | 'runner'
  | 'sandbox'
  | 'stacks'
  | 'components'
  | 'workflows'
  | 'health'

export const installStatusSuffix = (
  page: TInstallStatusPage,
  nested: boolean,
  health?: string
) => {
  if (!nested) {
    if (page === 'health') return `/resources?health=${health ?? ''}`
    return `/${page}`
  }
  switch (page) {
    case 'runner':
      return '/operations/runner'
    case 'sandbox':
      return '/resources/sandbox'
    case 'stacks':
      return '/resources'
    case 'components':
      return '/resources/components'
    case 'workflows':
      return '/deployments'
    case 'health':
      return '/health'
  }
}

export const installComponentStatusSuffix = ({
  nested,
  componentId,
  name,
  type,
}: {
  nested: boolean
  componentId?: string
  name?: string
  type?: string
}) => {
  if (!nested) return `/components/${componentId ?? ''}`
  const page =
    type && IMAGE_COMPONENT_TYPES.has(type)
      ? '/resources/images'
      : '/resources/components'
  if (!name) return page
  return `${page}?q=${encodeURIComponent(name)}`
}

export const installHref = ({
  orgId,
  appId,
  installId,
  suffix = '',
  nested = false,
}: TInstallHrefInput) => {
  if (!orgId || !installId) return ''
  const base =
    nested && appId
      ? `/${orgId}/apps/${appId}/installs/${installId}`
      : `/${orgId}/installs/${installId}`
  const page = nested ? nestedInstallSuffix(suffix) : suffix
  if (!page) return base
  if (page.startsWith('/') || page.startsWith('?') || page.startsWith('#')) {
    return `${base}${page}`
  }
  return `${base}/${page}`
}

export const installPathnameSuffix = (pathname: string, installId: string) => {
  const marker = `/installs/${installId}`
  const index = pathname.indexOf(marker)
  if (index === -1) return ''
  return pathname.slice(index + marker.length)
}

export const withAppInstallBreadcrumbs = (
  crumbs: TNavLink[],
  {
    nested,
    orgId,
    appId,
    appName,
    installId,
  }: {
    nested: boolean
    orgId?: string
    appId?: string
    appName?: string
    installId?: string
  }
): TNavLink[] => {
  if (!nested || !orgId || !appId || !installId) return crumbs
  const listPath = `/${orgId}/installs`
  const root = `/${orgId}/installs/${installId}`
  const nestedRoot = installHref({ orgId, appId, installId, nested: true })
  const mentionsInstall = crumbs.some(
    (crumb) => crumb.path === root || crumb.path.startsWith(`${root}/`)
  )
  if (!mentionsInstall) return crumbs

  const rewritten = crumbs
    .filter((crumb) => crumb.path !== listPath)
    .map((crumb) =>
      crumb.path === root || crumb.path.startsWith(`${root}/`)
        ? { ...crumb, path: `${nestedRoot}${crumb.path.slice(root.length)}` }
        : crumb
    )
  const installIndex = rewritten.findIndex((crumb) => crumb.path === nestedRoot)
  const appCrumbs: TNavLink[] = [
    { path: `/${orgId}/apps`, text: 'Apps' },
    { path: `/${orgId}/apps/${appId}`, text: appName ?? '' },
  ]
  if (installIndex === -1) return [...appCrumbs, ...rewritten]
  return [
    ...rewritten.slice(0, installIndex),
    ...appCrumbs,
    ...rewritten.slice(installIndex),
  ]
}

export const installBreadcrumbs = ({
  nested,
  orgId,
  orgName,
  appId,
  appName,
  installId,
  installName,
  legacy,
  tail = [],
}: {
  nested: boolean
  orgId?: string
  orgName?: string
  appId?: string
  appName?: string
  installId?: string
  installName?: string
  legacy: TNavLink[]
  tail?: { suffix: string; text?: string }[]
}): TNavLink[] => {
  if (!nested || !appId) return legacy
  return [
    { path: `/${orgId}`, text: orgName ?? '' },
    { path: `/${orgId}/apps`, text: 'Apps' },
    { path: `/${orgId}/apps/${appId}`, text: appName ?? '' },
    {
      path: installHref({ orgId, appId, installId, nested: true }),
      text: installName ?? '',
    },
    ...tail.map((item) => ({
      path: installHref({
        orgId,
        appId,
        installId,
        nested: true,
        suffix: item.suffix,
      }),
      text: item.text ?? '',
    })),
  ]
}
