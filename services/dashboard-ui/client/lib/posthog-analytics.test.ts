import { expect, test } from 'bun:test'
import { posthogRegistrationProps } from './posthog-analytics'

test('registration props include api_version from apiVersion input', () => {
  expect(
    posthogRegistrationProps({
      isByoc: false,
      version: '0.19.1109',
      apiVersion: '0.19.1107',
    })
  ).toEqual({
    deployment: 'cloud',
    nuon_version: '0.19.1109',
    api_version: '0.19.1107',
  })
})

test('registration props omit api_version when apiVersion is missing or empty', () => {
  expect(
    posthogRegistrationProps({ isByoc: false, version: '0.19.1109' })
  ).not.toHaveProperty('api_version')

  expect(
    posthogRegistrationProps({
      isByoc: false,
      version: '0.19.1109',
      apiVersion: '',
    })
  ).not.toHaveProperty('api_version')
})

test('registration props keep deployment, byoc_name, and nuon_version behavior', () => {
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
    api_version: '0.19.1107',
  })

  expect(posthogRegistrationProps({ isByoc: true })).toEqual({
    deployment: 'byoc',
  })

  expect(
    posthogRegistrationProps({ isByoc: false, byocName: '', version: '' })
  ).toEqual({ deployment: 'cloud' })
})
