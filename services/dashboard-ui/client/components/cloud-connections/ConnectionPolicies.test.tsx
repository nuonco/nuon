import { afterEach, expect, test } from 'bun:test'
import { cleanup, render, screen } from '@testing-library/react'
import type { TCloudConnection } from '@/types'
import { ConnectionPolicies, failedRunbookStep } from './ConnectionPolicies'
import { connection } from './__stories__/fixtures'

afterEach(cleanup)

const sellerConnection: TCloudConnection = {
  ...connection,
  name: 'acme-seller',
  preset: 'aws-marketplace-seller',
  setup: {
    ...connection.setup,
    preset: 'aws-marketplace-seller',
    permissions_policy: {
      Version: '2012-10-17',
      Statement: [
        {
          Effect: 'Allow',
          Action: ['aws-marketplace:ListEntities'],
          Resource: '*',
        },
      ],
    },
  },
}

test('seller connections show their permissions policy step', () => {
  render(<ConnectionPolicies connection={sellerConnection} />)
  expect(screen.getByText('Permissions policy')).toBeTruthy()
  expect(screen.getByText(/aws-marketplace:ListEntities/)).toBeTruthy()
  expect(
    screen.queryByText(
      "The permissions policy is managed in the customer's AWS account."
    )
  ).toBeNull()
})

test('seller catalog access failures point at the permissions step', () => {
  expect(
    failedRunbookStep({
      ...sellerConnection,
      status: 'error',
      status_message:
        'The role lacks aws-marketplace:ListEntities. Attach the AWS Marketplace seller permissions policy in step 3.',
    })
  ).toBe(3)
  expect(
    failedRunbookStep({
      ...sellerConnection,
      status: 'error',
      status_message: 'Not authorized to perform sts:AssumeRoleWithWebIdentity',
    })
  ).toBe(2)
})
