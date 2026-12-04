import { afterEach, expect, test } from 'bun:test'
import { getAppStackTemplate } from './get-app-stack-template'

const realFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = realFetch
})

test('getAppStackTemplate requests the stack-template path for the app config', async () => {
  const urls: string[] = []
  globalThis.fetch = Object.assign(
    async (input: Parameters<typeof fetch>[0]) => {
      urls.push(String(input))
      return new Response(JSON.stringify({ id: 'ast-1' }), {
        status: 200,
        headers: { 'content-type': 'application/json' },
      })
    },
    { preconnect: realFetch.preconnect }
  ) as typeof fetch

  const result = await getAppStackTemplate({
    appId: 'app1',
    configId: 'cfg1',
    orgId: 'org1',
  })

  expect(urls[0]).toContain('apps/app1/configs/cfg1/stack-template')
  expect(result.id).toBe('ast-1')
})
