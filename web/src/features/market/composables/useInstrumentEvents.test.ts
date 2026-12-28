import { createPinia, setActivePinia } from 'pinia'
import { effectScope, nextTick } from 'vue'
import { expect, it, vi } from 'vitest'
import { fetchEvent, fetchEvents } from '@/features/events/api'
import type { MarketEventDetail, MarketEventSummary } from '@/features/events/types'
import type { Candle } from '../types/chart'
import { useChartStore } from '../stores/chart'
import { useInstrumentEvents } from './useInstrumentEvents'

vi.mock('@/features/events/api', () => ({ fetchEvent: vi.fn(), fetchEvents: vi.fn() }))

it('locates an archived briefing event outside the most recent page', async () => {
  vi.useFakeTimers()
  const scope = effectScope()
  try {
    setActivePinia(createPinia())
    const chart = useChartStore()
    chart.candles = [{ time: 3600 }] as Candle[]
    chart.interval = '1h'
    chart.focusEvent = 'archived'
    vi.mocked(fetchEvents).mockResolvedValue({ items: [], limit: 50 })
    vi.mocked(fetchEvent).mockResolvedValue({ id: 'archived', startTime: 3650, symbols: ['BTC'] } as MarketEventDetail)
    const state = scope.run(() => useInstrumentEvents(() => true))!
    await vi.advanceTimersByTimeAsync(0)
    expect(state.bars.value.get('archived')).toBe(3600)
    chart.focusEvent = ''
    await vi.advanceTimersByTimeAsync(30000)
    expect(state.bars.value.get('archived')).toBe(3600)
  } finally {
    scope.stop()
    vi.clearAllMocks()
    vi.useRealTimers()
  }
})

it('remaps events after interval changes, ignores late detail and stops refreshing on close', async () => {
  vi.useFakeTimers()
  const scope = effectScope()
  try {
    setActivePinia(createPinia())
    const chart = useChartStore()
    chart.interval = '5m'
    chart.candles = [{ time: 300 }, { time: 600 }] as Candle[]
    const items = [{ id: 'a', startTime: 310 }, { id: 'b', startTime: 610 }] as MarketEventSummary[]
    vi.mocked(fetchEvents).mockResolvedValue({ items, limit: 50 })
    let finish!: (detail: MarketEventDetail) => void
    vi.mocked(fetchEvent).mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
      .mockResolvedValueOnce({ ...items[1], signals: [] })
    const state = scope.run(() => useInstrumentEvents(() => true))!
    await vi.advanceTimersByTimeAsync(0)
    expect(state.markers.value.map(m => m.time)).toEqual([300, 600])
    state.selected.value = 'a'
    await nextTick()
    state.selected.value = 'b'
    await nextTick()
    expect(vi.mocked(fetchEvent).mock.calls[0][1]?.aborted).toBe(true)
    finish({ id: 'a' } as MarketEventDetail)
    await vi.advanceTimersByTimeAsync(0)
    expect(state.detail.value?.id).toBe('b')
    chart.candles = [{ time: 300 }] as Candle[]
    chart.interval = '15m'
    await nextTick()
    expect(state.markers.value).toEqual([{ id: 'b', time: 300, count: 2, selected: true }])
    state.showMarks.value = false
    expect(state.markers.value).toEqual([])
    expect(state.events.value).toHaveLength(2)
    scope.stop()
    await vi.advanceTimersByTimeAsync(60000)
    expect(fetchEvents).toHaveBeenCalledTimes(1)
  } finally {
    scope.stop()
    vi.useRealTimers()
  }
})
