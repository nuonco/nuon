import { afterEach, expect, test } from 'bun:test'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from '@testing-library/react'
import type { TOverviewStage } from '@/components/branches/BranchOverview/overview-loading'
import { PreviewRunProgress, type TPreviewRunBuild } from './PreviewRunProgress'

afterEach(cleanup)

const stages = [
  { id: 'build-components', label: 'Build components', status: 'in-progress' },
  { id: 'plan', label: 'Plan', status: 'pending' },
] satisfies TOverviewStage[]

const builds: TPreviewRunBuild[] = [
  {
    component_id: 'cmp-api',
    component_name: 'api',
    component_type: 'external_image',
    status: 'success',
    change_reason: 'source_changed',
  },
  {
    component_id: 'sandbox',
    component_type: 'sandbox',
    component_name: 'Sandbox',
    status: 'success',
  },
  {
    component_id: 'stack',
    component_type: 'stack',
    component_name: 'Stack template',
    status: 'success',
  },
]

const renderPreview = (b = builds) =>
  render(<PreviewRunProgress stages={stages} builds={b} />)

test('lists the stack row, then the sandbox, then components, with no section headings', () => {
  renderPreview([builds[0], builds[1], builds[2]])
  expect(screen.queryByRole('region')).toBeNull()
  const text = document.body.textContent ?? ''
  expect(text.indexOf('Stack template')).toBeLessThan(text.indexOf('Sandbox'))
  expect(text.indexOf('Sandbox')).toBeLessThan(text.indexOf('api'))
})

test('has no sandbox row when the run has none', () => {
  renderPreview(builds.filter((b) => b.component_type !== 'sandbox'))
  expect(screen.queryByText('Sandbox')).toBeNull()
})

test('shows a stack-only run', () => {
  renderPreview([builds[2]])
  expect(screen.getByText('Stack template')).toBeTruthy()
})

test('a skipped stack row shows Not shareable and its skip reason once expanded', () => {
  const skipped = {
    ...builds[2],
    status: 'skipped',
    skip_reason: 'Needs runner v0.4.0',
  }
  renderPreview([builds[0], skipped])
  const section = document.body
  expect(within(section).getByText('Not shareable')).toBeTruthy()
  fireEvent.click(within(section).getByText('Stack template'))
  expect(within(section).getByText(/Needs runner v0.4.0/)).toBeTruthy()
})

test('a built stack row offers Download template once expanded', () => {
  const built = {
    ...builds[2],
    download_url: 'https://cdn.example.com/stack-template.json',
  }
  renderPreview([builds[0], built])
  const section = document.body
  fireEvent.click(within(section).getByText('Stack template'))
  expect(
    within(section).getByRole('button', { name: 'Download template' })
  ).toBeTruthy()
})
