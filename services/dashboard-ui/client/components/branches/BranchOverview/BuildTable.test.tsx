import { afterEach, describe, expect, mock, test } from 'bun:test'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from '@testing-library/react'
import { BuildTable } from './BuildTable'
import type { TChangedBuildRow } from './changed-builds'

afterEach(cleanup)

const api: TChangedBuildRow = {
  id: 'api',
  name: 'api',
  status: 'success',
  kind: 'component',
  componentId: 'cmp-api',
  changeReason: 'source_changed',
}
const sandbox: TChangedBuildRow = {
  id: 'sandbox',
  name: 'Sandbox',
  status: 'success',
  kind: 'sandbox',
  componentId: 'sandbox',
  changeReason: 'source_changed',
}
const stack = (o: Partial<TChangedBuildRow> = {}): TChangedBuildRow => ({
  id: 'stack',
  name: 'Stack template',
  status: 'success',
  kind: 'stack',
  href: 'https://cdn.example.com/stack-template.json',
  ...o,
})

describe('BuildTable', () => {
  test('renders one table with a single header row', () => {
    render(<BuildTable rows={[stack(), sandbox, api]} />)
    expect(screen.getAllByRole('table')).toHaveLength(1)
    expect(screen.getAllByText('Name')).toHaveLength(1)
    expect(screen.queryByRole('region')).toBeNull()
  })

  test('lists the stack row first, then the sandbox, then components', () => {
    render(<BuildTable rows={[api, sandbox, stack()]} />)
    const names = screen
      .getAllByRole('row')
      .slice(1)
      .map((r) => within(r).getAllByRole('cell')[0].textContent)
    expect(names).toEqual(['Stack template', 'Sandbox', 'api'])
  })

  test('shows a View build button on the sandbox row', () => {
    render(<BuildTable rows={[sandbox]} onSelectBuild={() => {}} />)
    expect(screen.getByRole('button', { name: 'View build' })).toBeTruthy()
  })

  test('shows the Name, Cause and Status column headers', () => {
    render(<BuildTable rows={[api]} />)
    for (const h of ['Name', 'Cause', 'Status'])
      expect(screen.getByText(h)).toBeTruthy()
    expect(screen.queryByText('Component name')).toBeNull()
  })

  test('labels a component cause as Source', () => {
    render(<BuildTable rows={[api]} />)
    expect(screen.getByText('Source')).toBeTruthy()
  })

  test('labels a reused stack as Reused', () => {
    render(
      <BuildTable
        rows={[stack({ status: 'skipped', changeReason: 'no_changes' })]}
      />
    )
    expect(screen.getByText('Reused')).toBeTruthy()
  })

  test('labels a skipped stack as Not shareable with the reason as a tooltip', () => {
    render(
      <BuildTable
        rows={[
          stack({
            status: 'skipped',
            href: undefined,
            skipReason: 'Needs runner v0.4.0',
          }),
        ]}
      />
    )
    expect(screen.getByText('Not shareable').getAttribute('title')).toBe(
      'Needs runner v0.4.0'
    )
    expect(screen.queryByText('Download template')).toBeNull()
  })

  test('offers Download template as a link on a stack row with a url', () => {
    render(<BuildTable rows={[stack()]} />)
    expect(
      screen
        .getByRole('link', { name: 'Download template' })
        .getAttribute('href')
    ).toBe('https://cdn.example.com/stack-template.json')
  })

  test('View build calls onSelectBuild with the row', () => {
    const onSelectBuild = mock(() => {})
    render(<BuildTable rows={[api]} onSelectBuild={onSelectBuild} />)
    fireEvent.click(screen.getByRole('button', { name: 'View build' }))
    expect(onSelectBuild).toHaveBeenCalledWith(api)
  })

  test('the stack name is plain text, not a link', () => {
    render(<BuildTable rows={[stack()]} />)
    expect(screen.queryByRole('link', { name: 'Stack template' })).toBeNull()
  })

  test('shows the empty message when there are no rows', () => {
    render(<BuildTable rows={[]} />)
    expect(screen.getByText('No builds for this run.')).toBeTruthy()
  })
})
