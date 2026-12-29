// @vitest-environment happy-dom
import { createPinia, setActivePinia } from 'pinia'
import { createApp, h, nextTick, type App } from 'vue'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { useAuthStore } from '@/features/auth/stores/auth'
import { useDisplayStore } from '@/stores/display'
import { createRule, listRules, updateRule } from '@/features/alerts/api'
import type { AlertRule } from '@/features/alerts/types'
import AlertToastHost from '@/features/alerts/AlertToastHost.vue'
import ChatDrawer from '@/features/ai/components/ChatDrawer.vue'
import { streamChat } from '@/features/ai/api'
import { useMarketStore } from '../stores/market'
import { useChartStore } from '../stores/chart'
import KlineDrawer from './KlineDrawer.vue'

vi.mock('vue-router', () => ({ useRouter: () => ({}) }))
vi.mock('@/features/alerts/api', () => ({ listRules: vi.fn(), createRule: vi.fn(), updateRule: vi.fn() }))
vi.mock('@/features/ai/api', () => ({ streamChat: vi.fn(), listConversations: async () => ({ items: [] }) }))
vi.mock('../api/expressNews', () => ({ fetchExpressNews: async () => ({ items: [] }) }))
vi.mock('@/features/events/api', () => ({ fetchEvents: async () => ({ items: [] }) }))
vi.mock('@/features/portfolio/api', () => ({
  getHoldings: async () => ({ holdings: [
    { assetType: 'crypto', symbol: 'BTC', quantity: 7.321, valueUsdt: 12345, valueCny: 86415 },
  ] }),
}))

const series = vi.hoisted(() => ({
  applyOptions: vi.fn(), createPriceLine: vi.fn(), removePriceLine: vi.fn(), setMarkers: vi.fn(), setData: vi.fn(), update: vi.fn(),
}))
vi.mock('lightweight-charts', () => ({
  ColorType: {}, CrosshairMode: {}, LineStyle: {}, TickMarkType: {},
  createChart: () => ({
    addCandlestickSeries: () => series, addHistogramSeries: () => series, addLineSeries: () => series,
    priceScale: () => ({ applyOptions: vi.fn() }), timeScale: () => ({ setVisibleLogicalRange: vi.fn() }),
    subscribeCrosshairMove: vi.fn(), subscribeClick: vi.fn(), remove: vi.fn(), applyOptions: vi.fn(),
  }),
}))

const once = { id: 1, symbol: 'BTCUSDT', assetType: 'spot', ruleType: 1, frequency: 'once',
  params: { target: 110 }, status: 'active' } as AlertRule
const result = (...items: AlertRule[]) => ({ items, total: items.length, page: 1, pageSize: 100 })
const submit = () => document.querySelector<HTMLButtonElement>('.quick-price button[type=submit]')!
const settle = () => vi.advanceTimersByTimeAsync(0)
let app: App
let receive: (message: object) => void

beforeEach(() => {
  vi.useFakeTimers()
  vi.resetAllMocks()
  vi.stubGlobal('WebSocket', class {
    onmessage?: (event: { data: string }) => void
    constructor() { receive = message => this.onmessage?.({ data: JSON.stringify(message) }) }
    close() {}
  })
  const pinia = createPinia()
  setActivePinia(pinia)
  useAuthStore().$patch({ token: 'test', user: { id: 1 } })
  useChartStore().visible = true
  useMarketStore().snapshot.quotes = [{ symbol: 'BTC', priceUsdt: 100, priceCny: 700, updatedAt: '', changeDayPct: 0, change24hPct: 0 }]
  vi.mocked(listRules).mockResolvedValue(result(once))
  app = createApp(() => [h(KlineDrawer), h(AlertToastHost), h(ChatDrawer)]).use(pinia)
  app.component('RouterLink', () => null)
})

afterEach(() => {
  app.unmount()
  document.body.replaceChildren()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

async function mount() {
  app.mount(document.body.appendChild(document.createElement('div')))
  await settle()
}

async function setTarget(value: string) {
  const input = document.querySelector<HTMLInputElement>('#instrument-price')!
  input.value = value
  input.dispatchEvent(new Event('input'))
  await nextTick()
}

it('shows the toast above the chart and removes only newly fired one-time rules', async () => {
  vi.mocked(listRules).mockResolvedValue(result(once, { ...once, id: 2, frequency: 'loop' }))
  await mount()
  receive({ type: 'inbox_snapshot', data: { items: [{ ruleId: 1, deliveryId: 10 }] } })
  receive({ type: 'alert', data: { ruleId: 2, deliveryId: 11 } })
  await nextTick()
  expect(document.querySelectorAll('.rule')).toHaveLength(2)
  document.querySelector<HTMLButtonElement>('.rule button')!.click()
  receive({ type: 'alert', data: { ruleId: 1, deliveryId: 12 } })
  await nextTick()
  const layer = (selector: string) => Number(getComputedStyle(document.querySelector(selector)!).zIndex)
  expect(layer('.toast-host')).toBeGreaterThan(layer('.kline-overlay'))
  expect(document.querySelectorAll('.rule')).toHaveLength(1)
  expect(document.querySelector('.quick-price')!.textContent).toContain('已失效')
  expect(submit().disabled).toBe(true)
})

it('reconciles missed notifications and stops polling after the drawer closes', async () => {
  await mount()
  vi.mocked(listRules).mockResolvedValue(result({ ...once, id: 2, params: { target: 130 } }))
  await vi.advanceTimersByTimeAsync(30000)
  expect(document.querySelector('.rule')!.textContent).toContain('130')
  expect(document.querySelectorAll('.rule')).toHaveLength(1)
  expect(listRules).toHaveBeenCalledTimes(2)
  useChartStore().close()
  await vi.advanceTimersByTimeAsync(60000)
  expect(listRules).toHaveBeenCalledTimes(2)
})

it('does not restore a fired one-time rule from an in-flight list response', async () => {
  let finish!: (data: ReturnType<typeof result>) => void
  vi.mocked(listRules).mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
  await mount()
  receive({ type: 'alert', data: { ruleId: 1, deliveryId: 12 } })
  finish(result(once))
  await settle()
  expect(document.querySelector('.rule')).toBeNull()
})

it('does not report success or restore a disabled rule after an edit', async () => {
  vi.mocked(updateRule).mockResolvedValue({ ...once, status: 'disabled' })
  await mount()
  document.querySelector<HTMLButtonElement>('.rule button')!.click()
  await setTarget('120')
  submit().click()
  await settle()
  expect(updateRule).toHaveBeenCalledWith('test', 1, { params: { target: 120 } })
  expect(document.querySelector('.rule')).toBeNull()
  expect(document.querySelector('.quick-price')!.textContent).toContain('已失效')
})

it('keeps the initial load error when opening the form and allows retry', async () => {
  vi.mocked(listRules).mockRejectedValueOnce(new Error('加载失败'))
  await mount()
  document.querySelector<HTMLButtonElement>('.instrument > .actions button')!.click()
  await setTarget('120')
  expect(document.querySelector('.quick-price [role=alert]')!.textContent).toContain('加载失败')
  expect(submit().disabled).toBe(true)
  document.querySelector<HTMLButtonElement>('.quick-price [role=alert] button')!.click()
  await settle()
  expect(document.querySelector('.quick-price [role=alert]')).toBeNull()
  expect(submit().disabled).toBe(false)
})

it('blocks stale index alerts until the live quote recovers', async () => {
  const quote = { id: 'us-aapl', name: 'Apple', price: 100, changePct: 1, updatedAt: '' }
  useChartStore().$patch({ kind: 'index', indexQuote: quote })
  useMarketStore().snapshot.indices = [{ ...quote, stale: true }]
  await mount()
  await setTarget('120')
  expect(submit().disabled).toBe(true)
  document.querySelector('form.quick-price')!.dispatchEvent(new Event('submit'))
  expect(createRule).not.toHaveBeenCalled()
  useMarketStore().snapshot.indices = [quote]
  await nextTick()
  expect(submit().disabled).toBe(false)
})

it('masks quantity and both valuations on instrument details, preserving portfolio weight', async () => {
  await mount()
  const button = Array.from(document.querySelectorAll<HTMLButtonElement>('.instrument .tabs button'))
    .find(el => el.textContent?.includes('持仓'))!
  button.click()
  await settle()
  const info = document.querySelector('.instrument')!
  expect(info.textContent).toContain('7.321')
  useDisplayStore().toggleAssets()
  await nextTick()
  expect(info.textContent).not.toMatch(/7\.321|12,?345|86,?415/)
  expect(info.textContent).toContain('100.00%')
  expect(info.textContent).toContain('••••••')
  useDisplayStore().toggleAssets()
})

it('never uses guest visibility while the token is valid but the account is still unknown', async () => {
  useAuthStore().user = null
  await mount()
  Array.from(document.querySelectorAll<HTMLButtonElement>('.instrument .tabs button'))
    .find(el => el.textContent?.includes('持仓'))!.click()
  await settle()
  const display = useDisplayStore()
  display.toggleAssets()
  await nextTick()
  expect(display.hideAssets).toBe(true)
  expect(document.querySelector('.instrument')?.textContent).not.toMatch(/7\.321|12,?345|86,?415/)
  expect(localStorage.getItem('marketpulse:preferences:guest')).toBeNull()
  useAuthStore().$patch({ user: { id: 2 } })
  await settle()
  expect(document.querySelector('.instrument')?.textContent).toContain('7.321')
})

it('recolours open candles, volume history and the next live volume tick', async () => {
  const chart = useChartStore()
  const bar = { time: 60, open: 10, close: 11, low: 8, high: 12, volume: 20 }
  chart.candles = [bar, { ...bar, time: 120, close: 9 }]
  await mount()
  const display = useDisplayStore()
  display.update({ colorMode: 'custom', customUpColor: '#aabbcc', customDownColor: '#ff9955' })
  await nextTick()
  expect(series.applyOptions).toHaveBeenCalledWith(expect.objectContaining({ upColor: '#aabbcc', downColor: '#ff9955' }))
  expect(series.setData).toHaveBeenCalledWith([
    { time: 60, value: 20, color: '#aabbcc73' }, { time: 120, value: 20, color: '#ff995573' },
  ])
  chart.candles = [bar, { ...bar, time: 120, volume: 35 }]
  await nextTick()
  expect(series.update).toHaveBeenCalledWith({ time: 120, value: 35, color: '#aabbcc73' })
  display.resetColors()
})

it('uses the exact FIL target and four decimal places on the candle axis', async () => {
  const chart = useChartStore()
  chart.symbol = 'FIL'
  chart.candles = [{ time: 60, open: 0.4, close: 0.4, low: 0.4, high: 0.4, volume: 1 }]
  vi.mocked(listRules).mockResolvedValue(result({ ...once, symbol: 'FILUSDT', params: { target: 0.4168 } }))
  await mount()
  expect(series.applyOptions).toHaveBeenLastCalledWith({ priceFormat: { type: 'price', precision: 4, minMove: 0.0001 } })
  expect(series.createPriceLine).toHaveBeenCalledWith(expect.objectContaining({ price: 0.4168 }))
  receive({ type: 'alert', data: { ruleId: 1, deliveryId: 1 } })
  await nextTick()
  expect(series.removePriceLine).toHaveBeenCalledTimes(1)
})

it('replaces a streaming BTC review with ETH and ignores late BTC output', async () => {
  let finish!: () => void
  const previous = new Promise<void>(resolve => { finish = resolve })
  vi.mocked(streamChat).mockImplementation(async function* (_, request) {
    if (request.context?.focusSymbol === 'BTC') await previous
    yield { event: 'token', data: { text: request.context!.focusSymbol! } }
  })
  await mount()
  const chart = useChartStore()
  for (const symbol of ['BTC', 'ETH']) {
    chart.symbol = chart.displayName = symbol
    await nextTick()
    document.querySelector<HTMLButtonElement>('.review')!.click()
    await settle()
  }
  finish()
  await settle()
  expect(vi.mocked(streamChat).mock.calls[0][2]?.aborted).toBe(true)
  expect(vi.mocked(streamChat).mock.calls.map(call => call[1].context?.focusSymbol)).toEqual(['BTC', 'ETH'])
  expect(document.querySelector('.bubble.assistant')!.textContent).toContain('ETH')
  expect(document.querySelector('.bubble.assistant')!.textContent).not.toContain('BTC')
})
