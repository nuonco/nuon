import { expect, test } from 'bun:test'
import { posthogRegistrationProps } from './posthog-analytics'

test('registration props include dashboard_version and api_version, and keep nuon_version', () => {
  expect(
    posthogRegistrationProps({
      isByoc: false,
      version: '0.19.1109',
      apiVersion: '0.19.1107',
    })
  ).toEqual({
    deployment: 'cloud',
    nuon_version: '0.19.1109',
    dashboard_version: '0.19.1109',
    api_version: '0.19.1107',
  })
})

test('registration props omit dashboard_version and nuon_version when version is missing or empty', () => {
  expect(posthogRegistrationProps({ isByoc: false })).toEqual({
    deployment: 'cloud',
  })

  expect(posthogRegistrationProps({ isByoc: false, version: '' })).toEqual({
    deployment: 'cloud',
  })
})

test('registration props omit api_version when apiVersion is missing or empty', () => {
  expect(
    posthogRegistrationProps({ isByoc: false, version: '0.19.1109' })
  ).toEqual({
    deployment: 'cloud',
    nuon_version: '0.19.1109',
    dashboard_version: '0.19.1109',
  })

  expect(
    posthogRegistrationProps({
      isByoc: false,
      version: '0.19.1109',
      apiVersion: '',
    })
  ).toEqual({
    deployment: 'cloud',
    nuon_version: '0.19.1109',
    dashboard_version: '0.19.1109',
  })
})

test('registration props keep api_version and omit version-derived props when version is empty', () => {
  expect(
    posthogRegistrationProps({
      isByoc: false,
      version: '',
      apiVersion: '0.19.1107',
    })
  ).toEqual({
    deployment: 'cloud',
    api_version: '0.19.1107',
  })
})

test('registration props keep deployment, byoc_name, nuon_version, dashboard_version, and api_version for BYOC', () => {
  expect(
    posthogRegistrationProps({
      isByoc: true,
      byocName: 'acme',
      version: '0.19.1109',
      apiVersion: '0.19.1107',
    })
  ).toEqual({
    deployment: 'byoc',
    byoc_name: 'acme',
    nuon_version: '0.19.1109',
    dashboard_version: '0.19.1109',
    api_version: '0.19.1107',
  })

  expect(posthogRegistrationProps({ isByoc: true })).toEqual({
    deployment: 'byoc',
  })

  expect(
    posthogRegistrationProps({ isByoc: false, byocName: '', version: '' })
  ).toEqual({ deployment: 'cloud' })
})
