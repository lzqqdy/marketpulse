// @vitest-environment happy-dom
import { createApp, nextTick, type App } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import CalendarDrawer from './CalendarDrawer.vue'
import ProviderStatusWidget from './ProviderStatusWidget.vue'
import { useMarketStore } from '../stores/market'
import { useProviderStore } from '../stores/providers'

vi.mock('vue-router', () => ({ useRouter: () => ({}) }))

const now = Date.parse('2026-12-31T23:59:45+08:00') / 1000
const row = (title: string, time: number, actual = '') => ({
  time, title, importance: 3,
  indicators: [{ name: '同比', previous: '0%', forecast: '', actual }],
})
const data = {
  fetchedAt: now, weekFetchedAt: now, stale: false, weekStale: false,
  events: [row('今日指标', now - 60, '0%'), row('明日指标', now + 120), row('上周指标', now - 7*86400), row('下周指标', now + 7*86400)],
}
const ok = (body: unknown) => ({ ok: true, json: async () => body })
let app: App | undefined
const request = vi.fn()
beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(now * 1000)
  vi.stubGlobal('fetch', request.mockReset())
  // happy-dom does not lay out the scroll area. Give each day 100px.
  vi.spyOn(HTMLElement.prototype, 'offsetTop', 'get').mockImplementation(function (this: HTMLElement) {
    return Array.from(document.querySelectorAll<HTMLElement>('[data-day]')).indexOf(this) * 100
  })
  vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(100)
})
afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

async function mount() {
  app = createApp(CalendarDrawer)
  app.mount(document.body.appendChild(document.createElement('div')))
  await vi.advanceTimersByTimeAsync(0)
}
const timeline = () => document.querySelector<HTMLElement>('[aria-label="财经日历时间轴"]')!
const dates = () => Array.from(document.querySelectorAll('h3 time'), t => t.getAttribute('datetime'))
const scroll = (top: number) => {
  timeline().scrollTop = top
  timeline().dispatchEvent(new Event('scroll'))
}

it('only renders days with events and rolls over at Beijing midnight', async () => {
  request.mockResolvedValue(ok(data))
  await mount()
  expect(request.mock.calls[0][0]).toBe('/api/v1/market/calendar')
  expect(document.body.textContent).toContain('已公布')
  expect(dates()).toEqual(['2026-12-24', '2026-12-31', '2027-01-01', '2027-01-07'])
  expect(timeline().scrollTop).toBe(100)
  expect(document.querySelector('[aria-current="date"] time')?.getAttribute('datetime')).toBe('2026-12-31')
  expect(Array.from(document.querySelectorAll('[aria-current="date"] ~ article td'), c => c.textContent)).toEqual(['0%', '—', '0%'])
  expect(document.body.textContent).toContain('上周指标')
  expect(document.body.textContent).toContain('下周指标')
  expect(document.body.textContent).toContain('明日指标')
  expect(request).toHaveBeenCalledTimes(1)
  request.mockResolvedValue(ok({ ...data, fetchedAt: now + 30 }))
  await vi.advanceTimersByTimeAsync(30_000)
  expect(document.querySelector('[aria-current="date"] time')?.getAttribute('datetime')).toBe('2027-01-01')
  expect(dates().at(-1)).toBe('2027-01-07')
  expect(document.querySelectorAll('article')).toHaveLength(4)
})

it('skips an empty today and jumps to the next event without changing the page boundaries', async () => {
  request.mockResolvedValueOnce(ok({ ...data, events: [row('昨日', now - 86400), row('明日', now + 120)] }))
    .mockResolvedValue(ok({ events: [] }))
  await mount()
  expect(dates()).toEqual(['2026-12-30', '2027-01-01'])
  expect(document.querySelector('[aria-current="date"]')).toBeNull()
  expect(timeline().scrollTop).toBe(100)
  timeline().scrollTop = 0
  document.querySelector<HTMLButtonElement>('button.today')!.click()
  expect(timeline().scrollTop).toBe(100)
  document.querySelectorAll<HTMLButtonElement>('button.more')[1].click()
  await vi.advanceTimersByTimeAsync(0)
  expect(request.mock.calls[1][0]).toBe('/api/v1/market/calendar?start=2027-01-08')
})

it('shows one empty state for a fully empty window and still allows paging', async () => {
  request.mockResolvedValueOnce(ok({ ...data, events: [] }))
    .mockResolvedValueOnce(ok({ events: [row('历史指标', now - 10*86400)] }))
  await mount()
  expect(dates()).toEqual([])
  expect(timeline().textContent).toContain('这段时间暂无重点经济数据')
  document.querySelector<HTMLButtonElement>('button.more')!.click()
  await vi.advanceTimersByTimeAsync(0)
  expect(dates()).toEqual(['2026-12-21'])
  expect(timeline().textContent).not.toContain('暂无重点经济数据')
})

it('loads a week at both ends, retains the visible date and keeps pages during refresh', async () => {
  request.mockResolvedValueOnce(ok(data))
    .mockResolvedValueOnce(ok({ events: [row('更早', now - 8*86400)] }))
    .mockResolvedValueOnce(ok({ events: [row('更晚', now + 8*86400)] }))
    .mockResolvedValue(ok(data))
  await mount()
  Object.defineProperty(timeline(), 'scrollHeight', { value: 2200 })
  scroll(45)
  scroll(25)
  await vi.advanceTimersByTimeAsync(0)
  expect(request).toHaveBeenCalledTimes(2)
  expect(request.mock.calls[1][0]).toBe('/api/v1/market/calendar?start=2026-12-17')
  expect(dates()).toHaveLength(5)
  expect(timeline().scrollTop).toBe(125)
  scroll(2180)
  await vi.advanceTimersByTimeAsync(0)
  expect(request.mock.calls[2][0]).toBe('/api/v1/market/calendar?start=2027-01-08')
  expect(dates()).toHaveLength(6)
  expect(new Set(dates()).size).toBe(6)
  expect(dates().at(-1)).toBe('2027-01-08')
  await vi.advanceTimersByTimeAsync(30_000)
  expect(document.body.textContent).toContain('更早')
  expect(document.body.textContent).toContain('更晚')
  expect(timeline().scrollTop).toBe(2180)
  document.querySelector<HTMLButtonElement>('button.today')!.click()
  expect(timeline().scrollTop).toBe(300)
})

it('retries only the failed edge and advances even over a week without releases', async () => {
  request.mockResolvedValueOnce(ok(data)).mockRejectedValueOnce(new Error('offline')).mockResolvedValue(ok({ events: [] }))
  await mount()
  scroll(12)
  await vi.advanceTimersByTimeAsync(0)
  expect(dates()).toHaveLength(4)
  expect(document.body.textContent).toContain('今日指标')
  const retry = document.querySelector<HTMLButtonElement>('button.more')!
  expect(retry.textContent).toContain('重试前 7 天')
  retry.click()
  await vi.advanceTimersByTimeAsync(0)
  expect(request.mock.calls[2][0]).toBe(request.mock.calls[1][0])
  expect(dates()).toHaveLength(4)
  retry.click()
  await vi.advanceTimersByTimeAsync(0)
  expect(request.mock.calls[3][0]).toBe('/api/v1/market/calendar?start=2026-12-10')
})

it('keeps the last response during a refresh failure and stops polling on close', async () => {
  request.mockResolvedValueOnce({ ok: false }).mockResolvedValueOnce(ok(data)).mockRejectedValue(new Error('offline'))
  await mount()
  expect(document.body.textContent).toContain('暂不可用')
  await vi.advanceTimersByTimeAsync(5000)
  await vi.advanceTimersByTimeAsync(30_000)
  expect(document.body.textContent).toContain('更新延迟')
  expect(document.body.textContent).toContain('明日指标')
  app!.unmount()
  app = undefined
  await vi.advanceTimersByTimeAsync(60_000)
  expect(request).toHaveBeenCalledTimes(3)
})

it('distinguishes a delayed surrounding schedule from fresh today data', async () => {
  request.mockResolvedValue(ok({ ...data, weekStale: true }))
  await mount()
  expect(document.body.textContent).toContain('今日指标')
  expect(document.body.textContent).toContain('明日指标')
  expect(document.body.textContent).toContain('更新延迟，今日数据正常')
})

it('does not present a missing weekly snapshot as an empty calendar', async () => {
  request.mockResolvedValue(ok({ ...data, events: [data.events[0]], weekStale: true, weekFetchedAt: 0 }))
  await mount()
  expect(document.body.textContent).toContain('仅今日可用')
  expect(document.body.textContent).not.toContain('暂无重点经济数据')
  expect(document.querySelector('footer')?.textContent).toContain('12-31 23:59')
})

it.each([
  { events: [data.events[0]], top: 100 },
  { events: [data.events[1]], top: 200 },
  { events: data.events.slice(0, 2), top: 100 },
])('opens the first briefing date at $top and resets the dock entry to today', async ({ events, top }) => {
  setActivePinia(createPinia())
  useMarketStore().ingestHealth = {
    status: 'ok', uptimeSec: 1, symbolCount: 0, storeVersion: 1, appMode: 'live',
    ingest: { calendar: 'ok' }, briefing: 'enabled',
  }
  const issue = { id: 8, edition: 'evening', cutoff: Date.parse('2026-12-31T20:00:00+08:00') / 1000 }
  request.mockImplementation(async (url: string) => {
    if (url === '/api/v1/briefings') return ok([issue])
    if (url === '/api/v1/briefings/8') return ok({ ...issue, quotes: [], events: [], news: [], calendar: events })
    return ok(data)
  })
  app = createApp(ProviderStatusWidget)
  app.component('RouterLink', () => null)
  app.mount(document.body.appendChild(document.createElement('div')))
  document.querySelector<HTMLButtonElement>('button[title="观澜日报"]')!.click()
  await vi.advanceTimersByTimeAsync(0)
  const link = Array.from(document.querySelectorAll('button')).find(b => b.textContent?.includes('查看财经日历'))
  link!.click()
  await vi.advanceTimersByTimeAsync(0)
  expect(timeline().scrollTop).toBe(top)
  for (const event of events) expect(document.body.textContent).toContain(event.title)
  document.querySelector<HTMLButtonElement>('button[aria-label="关闭财经日历"]')!.click()
  await nextTick()
  document.querySelector<HTMLButtonElement>('button[title="财经日历"]')!.click()
  await vi.advanceTimersByTimeAsync(0)
  expect(timeline().scrollTop).toBe(100)
})

it('groups Baidu calendar separately in provider health', async () => {
  setActivePinia(createPinia())
  const store = useProviderStore()
  request.mockResolvedValue(ok({ providers: [{ name: 'baidu_calendar', category: 'calendar' }] }))
  await store.refresh()
  expect(store.groups[0]).toMatchObject({ category: 'calendar', label: '财经日历' })
})
