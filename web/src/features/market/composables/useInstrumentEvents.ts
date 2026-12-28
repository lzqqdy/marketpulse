import { computed, ref, shallowRef, watch } from 'vue'
import { fetchEvent, fetchEvents } from '@/features/events/api'
import type { MarketEventDetail, MarketEventSummary } from '@/features/events/types'
import { useChartStore } from '../stores/chart'
import { eventBars, eventMarks } from '../utils/instrument'

export function useInstrumentEvents(enabled: () => boolean) {
  const chart = useChartStore()
  const rows = shallowRef<MarketEventSummary[]>([])
  const loading = ref(false)
  const error = ref('')
  const selected = ref('')
  const detail = shallowRef<MarketEventDetail>()
  const detailError = ref(false)
  const showMarks = ref(true)
  const start = computed(() => enabled() ? chart.candles[0]?.time : undefined)

  watch(start, (time, _, onCleanup) => {
    rows.value = []
    error.value = ''
    loading.value = false
    if (!time) return
    const controller = new AbortController()
    const { signal } = controller
    const focus = chart.focusEvent
    let pinned: MarketEventSummary | undefined
    let timer: ReturnType<typeof setTimeout>
    async function refresh() {
      try {
        const result = await fetchEvents({ symbol: chart.symbol, startTime: time, limit: 50 }, signal)
        if (signal.aborted) return
        if (focus && !result.items.some(e => e.id === focus)) {
          const ev = pinned ?? await fetchEvent(focus, signal).catch(() => null)
          if (signal.aborted) return
          if (ev?.symbols.includes(chart.symbol)) {
            pinned = ev
            result.items = [ev, ...result.items]
          }
        }
        rows.value = result.items
        error.value = ''
        if (!rows.value.some(e => e.id === selected.value)) selected.value = ''
      } catch {
        if (!signal.aborted) error.value = '异动加载失败'
      } finally {
        if (!signal.aborted) {
          loading.value = false
          timer = setTimeout(refresh, 30000)
        }
      }
    }
    loading.value = true
    void refresh()
    onCleanup(() => {
      clearTimeout(timer)
      controller.abort()
    })
  }, { immediate: true })

  // Live ticks change OHLC many times within the same bar. Only rebuild marks for new time slots.
  const slots = computed(() => rows.value.length ? chart.candles.map(c => c.time).join(',') : '')
  const bars = shallowRef(new Map<string, number>())
  watch([rows, slots, () => chart.interval], () => {
    bars.value = eventBars(rows.value, chart.candles, chart.interval)
  })
  const events = computed(() => rows.value.filter(row => bars.value.has(row.id)))
  const current = computed(() => events.value.find(row => row.id === selected.value))
  const markers = computed(() => showMarks.value ? eventMarks(bars.value, selected.value) : [])

  watch(() => current.value && current.value.id + ':' + current.value.updatedAt, async (_, __, onCleanup) => {
    detail.value = undefined
    detailError.value = false
    if (!current.value) return
    const controller = new AbortController()
    onCleanup(() => controller.abort())
    try {
      const data = await fetchEvent(current.value.id, controller.signal)
      if (!controller.signal.aborted) detail.value = data
    } catch {
      if (!controller.signal.aborted) detailError.value = true
    }
  })

  return { events, bars, markers, selected, current, detail, showMarks, loading, error, detailError }
}
