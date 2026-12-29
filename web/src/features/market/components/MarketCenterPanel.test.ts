// @vitest-environment happy-dom
import { createPinia } from 'pinia'
import { createApp, h, type App } from 'vue'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { fetchMarketCenter, fetchMarketCenterHeatmap } from '../api/marketCenter'
import type { Heatmap, MarketCenterResponse, MarketCode } from '../types/marketCenter'
import type { MarketClock } from '../composables/useMarketSessions'
import { useMarketStore } from '../stores/market'
import IndexGrid from './IndexGrid.vue'
import MarketCenterPanel from './MarketCenterPanel.vue'

vi.mock('../api/marketCenter', () => ({ fetchMarketCenter: vi.fn(), fetchMarketCenterHeatmap: vi.fn() }))

const timestamp = '2026-12-29T01:15:00Z'
const clock: MarketClock = { offset: 0, sessions: {
  ab: { state: 'open' }, hk: { state: 'break' }, us: { state: 'closed' },
} }
function response(market: MarketCode): MarketCenterResponse {
  return {
    market, source: 'baidu', fetchedAt: Date.parse(timestamp) / 1000,
    chgdiagram: { totalValue: market + '-data', bars: [], up: 2, down: 1, balance: 1 },
    heatmap: { items: [], sortKey: 'amount', typeCode: 'HY' }, fundflow: { groups: [] }, overview: { tabs: [] },
  }
}
let app: App
let root: HTMLElement
const settle = () => vi.advanceTimersByTimeAsync(0)
const select = (index: number) => root.querySelectorAll<HTMLButtonElement>('.market-tab')[index].click()
beforeEach(async () => {
  vi.useFakeTimers()
  vi.setSystemTime(Date.parse(timestamp))
  vi.mocked(fetchMarketCenter).mockImplementation(async market => response(market))
  const pinia = createPinia()
  useMarketStore(pinia).snapshot.indices = [{ id: 'hsi', name: '恒生', price: 123, changePct: 1, updatedAt: timestamp }]
  root = document.createElement('div')
  app = createApp(() => [h(MarketCenterPanel, { clock }), h(IndexGrid, { clock })]).use(pinia)
  app.mount(root)
  await settle()
})
afterEach(() => {
  app.unmount()
  vi.useRealTimers()
  vi.resetAllMocks()
})

it('shows both update times in Beijing time, including on non-China devices', () => {
  expect(root.querySelector('.mc-meta')?.textContent).toContain('09:15:00')
  expect(root.querySelector('.indices-meta')?.textContent).toContain('09:15:00')
})

it('discards the previous market when switching fails but keeps same-market data on refresh failure', async () => {
  vi.mocked(fetchMarketCenter).mockRejectedValueOnce(new Error('offline'))
  window.dispatchEvent(new Event('focus'))
  await settle()
  expect(root.textContent).toContain('ab-data')
  expect(root.querySelector('.mc-meta')?.textContent).toContain('缓存数据')
  vi.mocked(fetchMarketCenter).mockRejectedValueOnce(new Error('美股不可用'))
  select(2)
  await settle()
  expect(root.textContent).not.toContain('ab-data')
  expect(root.querySelector('.mc-meta')).toBeNull()
  expect(root.textContent).toContain('美股不可用')
})

it('ignores late center and heatmap responses after switching markets', async () => {
  let finishCenter!: (data: MarketCenterResponse) => void
  let finishHeatmap!: (data: Heatmap) => void
  vi.mocked(fetchMarketCenterHeatmap).mockImplementationOnce(() => new Promise(resolve => { finishHeatmap = resolve }))
  const metric = root.querySelector<HTMLSelectElement>('[aria-label="热力图指标"]')!
  metric.value = 'volume'
  metric.dispatchEvent(new Event('change'))
  vi.mocked(fetchMarketCenter).mockImplementationOnce(() => new Promise(resolve => { finishCenter = resolve }))
  select(2)
  await settle()
  expect(root.textContent).not.toContain('ab-data')
  select(1)
  await settle()
  finishCenter(response('us'))
  finishHeatmap({ ...response('ab').heatmap, sortKey: 'volume' })
  await settle()
  expect(root.textContent).toContain('hk-data')
  expect(root.textContent).not.toContain('us-data')
  expect(root.querySelector('.mc-meta')?.textContent).toContain('午休')
  expect(root.querySelector<HTMLSelectElement>('[aria-label="热力图指标"]')?.value).toBe('amount')
})
