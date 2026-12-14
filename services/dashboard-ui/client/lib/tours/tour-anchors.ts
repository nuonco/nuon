export type TTourAnchor = {
  description: string
  resolve: () => Element | null
}

const byText = (selector: string, text: string) => () =>
  Array.from(document.querySelectorAll(selector)).find((el) =>
    el.textContent?.trim().startsWith(text)
  ) ?? null

const sectionWithHeading = (heading: string) => () =>
  Array.from(document.querySelectorAll('main section')).find((section) =>
    Array.from(section.querySelectorAll('h1, h2, h3')).some(
      (h) => h.textContent?.trim() === heading
    )
  ) ?? null

const navLink = (text: string) => byText('aside nav a', text)

export const TOUR_ANCHORS: Record<string, TTourAnchor> = {
  'sidebar.org-switcher': {
    description: 'Organization switcher at the top of the sidebar',
    resolve: () => document.querySelector('aside .h-14'),
  },
  'main-nav.dashboard': {
    description: 'Dashboard link in the main nav',
    resolve: navLink('Dashboard'),
  },
  'main-nav.apps': {
    description: 'Apps link in the main nav',
    resolve: navLink('Apps'),
  },
  'main-nav.installs': {
    description: 'Installs link in the main nav (hidden unless turned on)',
    resolve: navLink('Installs'),
  },
  'main-nav.team': {
    description: 'Team link in the main nav',
    resolve: navLink('Team'),
  },
  'main-nav.settings': {
    description: 'Settings link in the main nav',
    resolve: navLink('Settings'),
  },
  'topbar.search': {
    description: 'Search button in the top bar',
    resolve: byText('main header button', 'Search'),
  },
  'topbar.user-menu': {
    description: 'User menu in the top bar',
    resolve: () => {
      const buttons = document.querySelectorAll('main header .ml-auto button')
      return buttons[buttons.length - 1] ?? null
    },
  },
  'dashboard.recent-updates': {
    description: 'Recent updates feed on the dashboard',
    resolve: sectionWithHeading('Recent updates'),
  },
  'dashboard.announcements': {
    description: 'Announcements column on the dashboard',
    resolve: () =>
      Array.from(document.querySelectorAll('main section')).find(
        (section) => section !== sectionWithHeading('Recent updates')()
      ) ?? null,
  },
  'fleet.summary': {
    description: 'Install counts at the top of the app fleet',
    resolve: () => null,
  },
  'fleet.first-branch': {
    description: 'First app branch and its install groups in the app fleet',
    resolve: () => null,
  },
  'fleet.filters': {
    description: 'Label, health, and other filters in the app fleet toolbar',
    resolve: () => null,
  },
  'branch.overview': {
    description: 'Latest run and commit at the top of a branch overview',
    resolve: () =>
      Array.from(document.querySelectorAll('h2')).find(
        (h) => h.textContent?.trim() === 'Overview'
      )?.parentElement ?? null,
  },
  'branch.first-group': {
    description: 'First deployment group on a branch deployment',
    resolve: () => document.querySelector('[id^="deployment-group-"]'),
  },
  'branch.approve': {
    description: 'Approve all button on the active deployment group',
    resolve: byText('button', 'Approve all'),
  },
  'reconcile.mode': {
    description:
      'Reconcile mode status badge and Manual/Continuous controls on the reconcile page',
    resolve: () => null,
  },
  'reconcile.target': {
    description: 'Desired configuration and install inputs on the reconcile page',
    resolve: () => null,
  },
  'reconcile.filters': {
    description: 'Search, type, drift, and visibility filters on the reconcile page',
    resolve: () => null,
  },
  'reconcile.first-stage': {
    description: 'First stage header and reconcile action on the reconcile page',
    resolve: () => null,
  },
}

export const resolveAnchor = (name?: string) =>
  name
    ? (document.querySelector(`[data-tour="${CSS.escape(name)}"]`) ??
      TOUR_ANCHORS[name]?.resolve() ??
      null)
    : null
