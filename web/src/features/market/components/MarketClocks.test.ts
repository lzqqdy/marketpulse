// @vitest-environment happy-dom
import { createApp, h, ref, type App } from 'vue'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import MarketClocks from './MarketClocks.vue'
import { useMarketSessions } from '../composables/useMarketSessions'

const noon = Date.parse('2026-12-29T12:00:00+08:00')
let app: App
const now = ref(0)
const root = document.createElement('div')
const mockFetch = vi.fn()

beforeEach(() => {
  vi.useFakeTimers()
  // The device clock is five minutes ahead of the server.
  now.value = noon + 300_000
  vi.setSystemTime(now.value)
  mockFetch.mockReset().mockImplementation(async () => {
    const serverTime = Date.now() - 300_000
    const ab = serverTime < noon + 5000
      ? { state: 'break', next: 'resume', at: noon + 5000 }
      : { state: 'open', next: 'close', at: noon + 3 * 3600_000 }
    return {
      ok: true,
      json: async () => ({ serverTime, sessions: {
        ab, hk: { state: 'unknown' }, us: { state: 'closed', next: 'open', at: noon + 10.5 * 3600_000 },
      } }),
    }
  })
  vi.stubGlobal('fetch', mockFetch)
  app = createApp({
    setup() {
      const clock = useMarketSessions()
      return () => clock.value ? h(MarketClocks, { clock: clock.value, now: now.value }) : null
    },
  })
})
afterEach(() => {
  if (root.hasChildNodes()) app.unmount()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

it('uses server time, ticks locally, then refreshes at the session boundary', async () => {
  app.mount(root)
  await vi.advanceTimersByTimeAsync(0)
  expect(root.textContent).toContain('00:00:05')
  expect(root.textContent).toContain('日历待更新')
  expect(root.textContent).toContain('22:30 开盘')
  now.value += 3000
  await vi.advanceTimersByTimeAsync(3000)
  expect(root.textContent).toContain('00:00:02')
  expect(mockFetch).toHaveBeenCalledTimes(1)
  now.value += 2100
  await vi.advanceTimersByTimeAsync(2100)
  expect(mockFetch).toHaveBeenCalledTimes(2)
  expect(root.textContent).toContain('交易中')
  expect(root.textContent).toContain('15:00 收盘')
})

it('recovers from an unavailable clock and cancels refreshes on unmount', async () => {
  mockFetch.mockRejectedValueOnce(new Error('offline'))
  app.mount(root)
  await vi.advanceTimersByTimeAsync(0)
  expect(root.textContent).toBe('')
  now.value += 30_000
  await vi.advanceTimersByTimeAsync(30_000)
  expect(root.textContent).toContain('交易中')
  app.unmount()
  await vi.advanceTimersByTimeAsync(3600_000)
  expect(mockFetch).toHaveBeenCalledTimes(2)
})
