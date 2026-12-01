import { afterEach, describe, expect, test } from 'bun:test'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { StackBuildRowDetail } from './BuildStep'
import type { TStackTemplateBuildRow } from './stack-template-fixtures'

afterEach(cleanup)

// Fixture states from the Phase 0 mockup (BuildStep.stories.tsx):
// StackTemplateBuilt, StackTemplateReused, StackTemplateSkippedRunnerToken,
// StackTemplateSkippedPhoneHome, StackTemplateSkippedUnparametrizedField,
// StackTemplateFailed and StackTemplateInProgress.
const builtRow: TStackTemplateBuildRow = {
  component_id: 'stack',
  component_type: 'stack',
  component_name: 'Stack template',
  status: 'success',
  change_reason: 'source_changed',
  platform: 'aws',
  download_url:
    'https://cdn.nuon.co/templates/acme-app/appc5jr0n8v1a1xwm0s3z2kf0/stack-template.json',
}

const reusedRow: TStackTemplateBuildRow = {
  component_id: 'stack',
  component_type: 'stack',
  component_name: 'Stack template',
  status: 'skipped',
  change_reason: 'no_changes',
  platform: 'aws',
  download_url:
    'https://cdn.nuon.co/templates/acme-app/appc5jr0n8v1a1xwm0s3z2kf0/stack-template.json',
}

const skippedRunnerTokenRow: TStackTemplateBuildRow = {
  component_id: 'stack',
  component_type: 'stack',
  component_name: 'Stack template',
  status: 'skipped',
  platform: 'aws',
  skip_reason:
    'The runner nested template declares a RunnerApiToken parameter. Upgrade the runner nested template to v0.4.0 or newer to get a shared stack template.',
}

const skippedPhoneHomeRow: TStackTemplateBuildRow = {
  component_id: 'stack',
  component_type: 'stack',
  component_name: 'Stack template',
  status: 'skipped',
  platform: 'aws',
  skip_reason:
    'Phone-home auth is not active for this platform, so the runner has no way to fetch its token from a shared template.',
}

const skippedFieldRow: TStackTemplateBuildRow = {
  component_id: 'stack',
  component_type: 'stack',
  component_name: 'Stack template',
  status: 'skipped',
  platform: 'aws',
  skip_reason:
    'The IAM policy field "resource_arn_prefix" references install state that cannot be expressed as a template parameter.',
}

const failedRow: TStackTemplateBuildRow = {
  component_id: 'stack',
  component_type: 'stack',
  component_name: 'Stack template',
  status: 'error',
  platform: 'aws',
  error_message: 'Rendering the AWS nested stack parameters failed.',
}

const inProgressRow: TStackTemplateBuildRow = {
  component_id: 'stack',
  component_type: 'stack',
  component_name: 'Stack template',
  status: 'in-progress',
  platform: 'aws',
}

describe('StackBuildRowDetail', () => {
  test('a built template shows the CloudFormation label and a download button', () => {
    render(<StackBuildRowDetail build={builtRow} />)

    expect(
      screen.getByText(/CloudFormation template built for this app version\./)
    ).toBeTruthy()
    expect(
      screen.getByRole('button', { name: 'Download template' })
    ).toBeTruthy()
  })

  test('a reused template shows it was reused and still offers a download', () => {
    render(<StackBuildRowDetail build={reusedRow} />)

    expect(
      screen.getByText(/Reused from an earlier run\. No stack inputs changed\./)
    ).toBeTruthy()
    expect(
      screen.getByRole('button', { name: 'Download template' })
    ).toBeTruthy()
  })

  test('a template skipped for a pre-v0.4.0 runner shows that skip reason and no download button', () => {
    render(<StackBuildRowDetail build={skippedRunnerTokenRow} />)

    expect(screen.getByText(/Not shareable:/)).toBeTruthy()
    expect(screen.getByText(/RunnerApiToken parameter/)).toBeTruthy()
    expect(
      screen.queryByRole('button', { name: 'Download template' })
    ).toBeNull()
  })

  test('a template skipped for missing phone-home auth shows that skip reason', () => {
    render(<StackBuildRowDetail build={skippedPhoneHomeRow} />)

    expect(screen.getByText(/Phone-home auth is not active/)).toBeTruthy()
    expect(
      screen.queryByRole('button', { name: 'Download template' })
    ).toBeNull()
  })

  test('a template skipped for an unparametrizable field names the field', () => {
    render(<StackBuildRowDetail build={skippedFieldRow} />)

    expect(screen.getByText(/resource_arn_prefix/)).toBeTruthy()
    expect(
      screen.queryByRole('button', { name: 'Download template' })
    ).toBeNull()
  })

  test('a failed render shows the error message and no download button', () => {
    render(<StackBuildRowDetail build={failedRow} />)

    expect(
      screen.getByText('Rendering the AWS nested stack parameters failed.')
    ).toBeTruthy()
    expect(
      screen.queryByRole('button', { name: 'Download template' })
    ).toBeNull()
  })

  test('an in-progress render shows a building message and no download button', () => {
    render(<StackBuildRowDetail build={inProgressRow} />)

    expect(screen.getByText('Building the stack template…')).toBeTruthy()
    expect(
      screen.queryByRole('button', { name: 'Download template' })
    ).toBeNull()
  })

  test('clicking download calls the onDownload handler instead of only window.open', () => {
    let received: TStackTemplateBuildRow | undefined
    render(
      <StackBuildRowDetail
        build={builtRow}
        onDownload={(build) => {
          received = build
        }}
      />
    )

    fireEvent.click(screen.getByRole('button', { name: 'Download template' }))

    expect(received).toBe(builtRow)
  })
})
