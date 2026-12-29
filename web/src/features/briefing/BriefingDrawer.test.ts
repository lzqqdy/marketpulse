// @vitest-environment happy-dom
import { createPinia, setActivePinia } from 'pinia'
import { createApp, h, nextTick, type App } from 'vue'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { useAuthStore } from '@/features/auth/stores/auth'
import { useDisplayStore } from '@/stores/display'
import { useChartStore } from '@/features/market/stores/chart'
import { briefing, type Report, type Subscription } from './api'
import BriefingDrawer from './BriefingDrawer.vue'
import BriefingSettings from './BriefingSettings.vue'

vi.mock('./api', () => ({
  briefing: { issues: vi.fn(), get: vi.fn(), read: vi.fn(), preview: vi.fn(), subscription: vi.fn(), save: vi.fn() },
}))

const sub: Subscription = {
  morning: true, evening: false, inApp: true, pushPlus: true, includeHoldings: true, pushAmounts: false,
}
const example: Report = {
  id: 8, edition: 'morning', cutoff: 1798416000,
  quotes: [{ id: 'BTC', name: 'BTC', price: 100, change: -2.5 }],
  events: [], news: [], personal: { total: 123456, asOf: 1798416000, movers: [] },
}
const flush = () => vi.advanceTimersByTimeAsync(0)
let app: App

beforeEach(() => {
  vi.useFakeTimers()
  vi.resetAllMocks()
  setActivePinia(createPinia())
  useAuthStore().$patch({ token: 'self', user: { id: 1 } })
  const issues = [
    { id: 8, edition: 'morning', cutoff: example.cutoff, unread: true },
    { id: 7, edition: 'evening', cutoff: example.cutoff - 43200 },
  ] as const
  vi.mocked(briefing.issues).mockImplementation(async (_, __, edition) =>
    issues.filter(i => !edition || i.edition === edition).map(i => ({ ...i })))
  vi.mocked(briefing.get).mockImplementation(async (_, id) => ({ ...example, ...issues.find(i => i.id === id), id }))
  vi.mocked(briefing.read).mockResolvedValue({})
  vi.mocked(briefing.subscription).mockResolvedValue({ ...sub })
})

afterEach(() => {
  app.unmount()
  document.body.replaceChildren()
  vi.useRealTimers()
})

async function mount(settings = false, preview?: Subscription) {
  app = createApp(() => settings ? h(BriefingSettings, { portfolio: true }) : h(BriefingDrawer, { preview }))
  app.component('RouterLink', () => null)
  app.mount(document.body.appendChild(document.createElement('div')))
  await flush()
}

it('marks just the opened issue read, masks amounts again on issue change, and omits unknown delta', async () => {
  await mount()
  expect(briefing.read).toHaveBeenCalledWith('self', 8)
  expect(document.body.textContent).toContain('昨日 20:00 至今日 08:00')
  expect(document.body.textContent).toContain('暂无昨日快照')
  expect(document.body.textContent).not.toContain('123,456')
  document.querySelector<HTMLButtonElement>('[aria-label="显示金额"]')!.click()
  await nextTick()
  expect(document.body.textContent).toContain('123,456')
  const history = document.querySelector('select')!
  history.value = '7'
  history.dispatchEvent(new Event('change'))
  await flush()
  expect(briefing.get).toHaveBeenLastCalledWith('self', 7)
  expect(document.body.textContent).not.toContain('123,456')
  expect(briefing.read).toHaveBeenCalledTimes(1)
})

it('conceals an open report immediately and never reveals it automatically', async () => {
  await mount()
  document.querySelector<HTMLButtonElement>('[aria-label="显示金额"]')!.click()
  await nextTick()
  expect(document.body.textContent).toContain('123,456')
  useDisplayStore().toggleAssets()
  await nextTick()
  expect(document.body.textContent).not.toContain('123,456')
  expect(document.querySelector('.assets button')).toBeNull()
  useDisplayStore().toggleAssets()
  await nextTick()
  expect(document.body.textContent).not.toContain('123,456')
  expect(document.querySelector('[aria-label="显示金额"]')).not.toBeNull()
})

it('shows the stored calendar with the correct day in each edition', async () => {
  const cutoff = Date.parse('2026-12-31T20:00:00+08:00') / 1000
  vi.mocked(briefing.get).mockResolvedValueOnce({
    ...example, edition: 'evening', cutoff, calendar: [{ time: cutoff + 6 * 3600, title: '美联储利率决议' }],
  })
  await mount()
  expect(document.body.textContent).toContain('今晚关注')
  expect(document.body.textContent).toContain('次日 02:00')
  expect(document.body.textContent).toContain('美联储利率决议')
})

it('previews the public report without changing subscriptions or read state', async () => {
  vi.mocked(briefing.preview).mockResolvedValue(null)
  await mount(false, sub)
  expect(briefing.get).toHaveBeenCalledWith('', 8)
  expect(briefing.issues).toHaveBeenCalledWith('self', undefined, 'morning')
  expect(briefing.preview).toHaveBeenCalledWith('self')
  expect(briefing.read).not.toHaveBeenCalled()
  expect(briefing.save).not.toHaveBeenCalled()
  expect(document.body.textContent).toContain('微信不发送资产金额')
  expect(document.querySelector('.assets')).toBeNull()
})

it('previews the last evening issue when the latest public report is a morning issue', async () => {
  await mount(false, { ...sub, morning: false, evening: true, includeHoldings: false })
  expect(briefing.get).toHaveBeenCalledWith('', 7)
  expect(document.body.textContent).toContain('观澜晚报')
  expect(briefing.read).not.toHaveBeenCalled()
})

it('does not silently substitute an unavailable edition', async () => {
  vi.mocked(briefing.issues).mockResolvedValue([])
  await mount(false, { ...sub, morning: false, evening: true })
  expect(document.body.textContent).toContain('暂无已发布的晚报')
  expect(briefing.get).not.toHaveBeenCalled()
})

it('labels crypto and Alpha holdings separately', async () => {
  vi.mocked(briefing.get).mockResolvedValue({
    ...example, personal: { total: 100, asOf: example.cutoff, movers: [
      { symbol: 'ETH', period: 'day', change: 2 }, { symbol: 'AAPL', period: '24h', change: -3 },
    ] },
  })
  await mount()
  const text = document.querySelector('.assets')!.textContent
  expect(text).toContain('ETH 日内 +2.00%')
  expect(text).toContain('AAPL 24 小时 -3.00%')
})

it('opens the existing chart from a report quote', async () => {
  const open = vi.spyOn(useChartStore(), 'open').mockImplementation(() => {})
  await mount()
  document.querySelector<HTMLButtonElement>('.quote')!.click()
  expect(open).toHaveBeenCalledWith('BTC')
})

it('revokes the amount permission when the user switches off PushPlus', async () => {
  vi.mocked(briefing.subscription).mockResolvedValue({ ...sub, pushAmounts: true })
  vi.mocked(briefing.save).mockImplementation(async (_, data) => data)
  await mount(true)
  const boxes = document.querySelectorAll<HTMLInputElement>('input[type=checkbox]')
  expect(boxes[5].checked).toBe(true)
  boxes[3].click()
  await nextTick()
  document.querySelector('form')!.dispatchEvent(new Event('submit'))
  await flush()
  expect(briefing.save).toHaveBeenCalledWith('self', { ...sub, pushPlus: false, pushAmounts: false })
})
