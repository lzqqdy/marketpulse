// @vitest-environment happy-dom
import { createPinia, setActivePinia } from 'pinia'
import { createApp, nextTick } from 'vue'
import { expect, it, vi } from 'vitest'
import { useAuthStore } from '@/features/auth/stores/auth'
import { useDisplayStore } from '@/stores/display'
import AssetCenterPanel from './AssetCenterPanel.vue'
import { getOverview } from './api'
import type { PortfolioOverview } from './types'

vi.mock('./api', () => {
  const item = { assetType: 'crypto', symbol: 'BTC', quantity: 4.55, valueCny: 123456, valueUsdt: 17636, changeCny: 3456, weightPct: 100 }
  const point = { date: '2026-12-01', totalValueCny: 123456, dailyProfit: 3456, dailyProfitRate: 0.0288, totalProfit: 3456, totalProfitRate: 0.0288 }
  return {
    getOverview: vi.fn(async () => ({ totalCny: 123456, totalUsdt: 17636, today: { pnlCny: 3456, pnlPct: 2.88 } })),
    putSettings: async () => ({ principalCny: 120000 }),
    getHoldings: async () => ({ principalCny: 120000, holdings: [item] }),
    getEligibleSymbols: async () => ({ crypto: [], alpha: [] }),
    listSnapshots: async () => ({ items: [point], total: 1, page: 1, pageSize: 10 }),
    getReportSeries: async () => ({ summary: { startCny: 120000, endCny: 123456, pnlCny: 3456, pnlPct: 2.88 }, points: [point] }),
    getReportAllocation: async () => ({ totalCny: 123456, items: [item] }),
  }
})

const chart = vi.hoisted(() => vi.fn())
vi.mock('lightweight-charts', () => ({
  ColorType: {}, CrosshairMode: {}, LineType: {},
  createChart: (_: unknown, options: unknown) => {
    chart(options)
    const series = () => ({ setData() {}, applyOptions() {}, setMarkers() {} })
    return {
      addAreaSeries: series, addLineSeries: series, addHistogramSeries: series,
      timeScale: () => ({ fitContent() {}, subscribeVisibleLogicalRangeChange() {}, getVisibleLogicalRange: () => null }),
      subscribeCrosshairMove() {}, remove() {}, applyOptions() {},
    }
  },
}))

it('masks holdings, snapshots, report labels and chart axes while keeping percentages and drafts', async () => {
  localStorage.clear()
  const pinia = createPinia()
  setActivePinia(pinia)
  useAuthStore().$patch({ token: 'test', user: { id: 1 } })
  const app = createApp(AssetCenterPanel).use(pinia)
  const root = document.body.appendChild(document.createElement('div'))
  const checkHidden = () => {
    expect(root.textContent).not.toMatch(/123,456|17,636|3,456|120,000|4\.55/)
    expect(root.textContent).toContain('2.88%')
    expect(root.textContent).toContain('••••••')
  }
  try {
    app.mount(root)
    await vi.waitFor(() => expect(root.querySelector('.holdings-table')?.textContent).toContain('123,456'))
    expect(root.querySelector('.snapshots-panel')?.textContent).toContain('123,456')
    const input = root.querySelector<HTMLInputElement>('.qty')!
    input.value = '9.75'
    input.dispatchEvent(new Event('input'))
    root.querySelector<HTMLButtonElement>('.eye')!.click()
    await nextTick()
    checkHidden()
    expect(root.querySelector('.holdings-panel input')).toBeNull()
    useDisplayStore().toggleAssets()
    await nextTick()
    expect(root.querySelector<HTMLInputElement>('.qty')?.value).toBe('9.75')
    useDisplayStore().toggleAssets()
    root.querySelectorAll<HTMLButtonElement>('.subtab')[1].click()
    await vi.waitFor(() => expect(root.querySelector('.donut-wrap')?.textContent).toContain('100.00%'))
    checkHidden()
    expect(chart.mock.calls.filter(([o]) => !o.rightPriceScale.visible && !o.crosshair.horzLine.labelVisible)).toHaveLength(3)
    useDisplayStore().toggleAssets()
    await nextTick()
    expect(root.textContent).toContain('123,456')
  } finally {
    app.unmount()
    root.remove()
    localStorage.clear()
  }
})

it('skips overlapping polls and ignores a slow initial response after a save refresh', async () => {
  vi.useFakeTimers()
  const pinia = createPinia()
  useAuthStore(pinia).$patch({ token: 'test', user: { id: 1 } })
  let finish!: (value: PortfolioOverview) => void
  vi.mocked(getOverview).mockClear().mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
  const app = createApp(AssetCenterPanel).use(pinia)
  const root = document.createElement('div')
  try {
    app.mount(root)
    await vi.advanceTimersByTimeAsync(5000)
    expect(getOverview).toHaveBeenCalledTimes(1)
    root.querySelector<HTMLButtonElement>('.principal button')!.click()
    await vi.advanceTimersByTimeAsync(0)
    expect(getOverview).toHaveBeenCalledTimes(2)
    finish({ totalUsdt: 111 } as PortfolioOverview)
    await vi.advanceTimersByTimeAsync(0)
    expect(root.querySelector('.total-main')?.textContent).toBe('17,636.00')
  } finally {
    app.unmount()
    vi.useRealTimers()
  }
})
