import { expect, test } from 'bun:test'
import { joinDestination } from './join-destination'

const trustedUrls = ['https://app.example.com', 'https://auth.example.com/']

test.each([
  [null, '/org1'],
  ['https://auth.example.com/oauth/finish?rid=1', 'https://auth.example.com/oauth/finish?rid=1'],
  ['https://app.example.com/org1/apps', 'https://app.example.com/org1/apps'],
  ['https://app.example.com.evil.test/', '/org1'],
  ['https://app.example.com@evil.test/', '/org1'],
  ['//evil.test', '/org1'],
  ['javascript:alert(1)', '/org1'],
])('return url %p goes to %p', (returnUrl, want) => {
  expect(joinDestination({ orgId: 'org1', returnUrl, trustedUrls })).toBe(want)
})
