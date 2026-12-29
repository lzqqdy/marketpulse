import { computed, ref, shallowRef, watch, onUnmounted, type Ref } from 'vue'
import {
  createChart,
  ColorType,
  CrosshairMode,
  LineStyle,
  TickMarkType,
  type IPriceLine,
  type IChartApi,
  type ISeriesApi,
  type CandlestickData,
  type HistogramData,
  type LineData,
  type Time,
  type UTCTimestamp,
} from 'lightweight-charts'
import type { Candle } from '@/features/market/types/chart'
import { KLINE_INITIAL_VISIBLE_BARS } from '@/features/market/types/chart'
import { useDisplayStore } from '@/stores/display'
import type { EventMark } from '../utils/instrument'
import type { AlertRule } from '@/features/alerts/types'
import { formatTime } from '@/utils/format'

const MA_LINES = [
  { period: 5, color: '#f0b90b' },
  { period: 10, color: '#22d3ee' },
  { period: 20, color: '#9b7dd4' },
  { period: 60, color: '#f97316' },
] as const

function ma(values: number[], period: number): (number | null)[] {
  const out: (number | null)[] = []
  for (let i = 0; i < values.length; i++) {
    if (i < period - 1) {
      out.push(null)
      continue
    }
    let sum = 0
    for (let j = 0; j < period; j++) sum += values[i - j]
    out.push(sum / period)
  }
  return out
}

interface ChartOverlays {
  events: Ref<EventMark[]>
  rules: Ref<AlertRule[]>
  openEvent: (id: string) => void
  openRule: (id: number) => void
}

export function useKlineChart(container: Ref<HTMLElement | null>, candles: Ref<Candle[]>, overlays: ChartOverlays) {
  const display = useDisplayStore()
  const chartRef = shallowRef<IChartApi | null>(null)
  const candleSeries = shallowRef<ISeriesApi<'Candlestick'> | null>(null)
  const volumeSeries = shallowRef<ISeriesApi<'Histogram'> | null>(null)
  const maSeries = shallowRef<ISeriesApi<'Line'>[]>([])
  const crosshairPrice = ref<number | null>(null)
  const crosshairTime = ref<string>('')
  const crosshairCandle = ref<Candle | null>(null)
  const crosshairPoint = ref<{ x: number; y: number } | null>(null)
  const pinnedCandle = ref<Candle | null>(null)
  const pinnedPoint = ref<{ x: number; y: number } | null>(null)
  const detailCandle = computed(() => pinnedCandle.value ?? crosshairCandle.value)
  const detailPoint = computed(() => pinnedPoint.value ?? crosshairPoint.value)
  const detailPinned = computed(() => pinnedCandle.value != null)

  let ro: ResizeObserver | null = null
  let themeObserver: MutationObserver | null = null
  let priceLines: IPriceLine[] = []

  function resetInteraction() {
    crosshairPrice.value = null
    crosshairTime.value = ''
    crosshairCandle.value = null
    crosshairPoint.value = null
    pinnedCandle.value = null
    pinnedPoint.value = null
  }

  function destroyChart() {
    priceLines = []
    ro?.disconnect()
    ro = null
    chartRef.value?.remove()
    chartRef.value = null
    candleSeries.value = null
    volumeSeries.value = null
    maSeries.value = []
  }

  function cssVar(name: string, fallback: string) {
    const value = getComputedStyle(document.documentElement).getPropertyValue(name).trim()
    return value || fallback
  }

  let volumeUp: string
  let volumeDown: string
  function candleColors() {
    const up = cssVar('--up', '#f6465d')
    const down = cssVar('--down', '#0ecb81')
    volumeUp = up + '73'
    volumeDown = down + '73'
    return {
      upColor: up, downColor: down,
      borderUpColor: up, borderDownColor: down,
      wickUpColor: up, wickDownColor: down,
    }
  }

  function buildChart() {
    const el = container.value
    if (!el) return

    destroyChart()

    const bg = cssVar('--panel', '#0b0e11')
    const text = cssVar('--muted', '#848e9c')
    const line = cssVar('--line', '#2b3139')
    const muted = cssVar('--muted-2', '#5f5f5f')

    const chart = createChart(el, {
      layout: {
        background: { type: ColorType.Solid, color: bg },
        textColor: text,
        fontFamily: "'PingFang SC', 'Microsoft YaHei', sans-serif",
      },
      grid: {
        vertLines: { color: line },
        horzLines: { color: line },
      },
      crosshair: {
        mode: CrosshairMode.Normal,
        vertLine: { color: muted, labelBackgroundColor: line },
        horzLine: { color: muted, labelBackgroundColor: line },
      },
      rightPriceScale: {
        borderColor: line,
        scaleMargins: { top: 0.08, bottom: 0.22 },
      },
      timeScale: {
        borderColor: line,
        timeVisible: true,
        secondsVisible: false,
        rightOffset: 6,
        // Match the local times in the event list without shifting the candle timestamps.
        tickMarkFormatter: (time: Time, type: TickMarkType) => typeof time === 'number' && type >= TickMarkType.Time
          ? formatTime(time * 1000).slice(11, 16) : null,
      },
      localization: { timeFormatter: (time: Time) => formatTime(Number(time) * 1000).slice(5, 16) },
      width: el.clientWidth,
      height: el.clientHeight,
    })

    const candles_s = chart.addCandlestickSeries({
      ...candleColors(),
      priceLineVisible: true,
      lastValueVisible: true,
    })

    const vol = chart.addHistogramSeries({
      color: volumeUp,
      priceFormat: { type: 'volume' },
      priceScaleId: 'volume',
    })
    chart.priceScale('volume').applyOptions({
      scaleMargins: { top: 0.82, bottom: 0 },
    })

    const lines = MA_LINES.map((line) =>
      chart.addLineSeries({
        color: line.color,
        lineWidth: 1,
        priceLineVisible: false,
        lastValueVisible: false,
        crosshairMarkerVisible: false,
      }),
    )

    function candleFromData(d: CandlestickData | undefined): Candle | null {
      if (!d || !('close' in d)) return null
      const time = d.time as number
      return {
        time,
        open: d.open,
        high: d.high,
        low: d.low,
        close: d.close,
        volume: candles.value.find((c) => c.time === time)?.volume ?? 0,
      }
    }

    chart.subscribeCrosshairMove((param) => {
      if (!param.time || !param.seriesData.size) {
        crosshairPrice.value = null
        crosshairTime.value = ''
        crosshairCandle.value = null
        crosshairPoint.value = null
        return
      }
      const d = param.seriesData.get(candles_s) as CandlestickData | undefined
      const candle = candleFromData(d)
      if (candle) {
        if (pinnedCandle.value && pinnedCandle.value.time !== candle.time) {
          pinnedCandle.value = null
          pinnedPoint.value = null
        }
        crosshairPrice.value = candle.close
        crosshairCandle.value = candle
        crosshairPoint.value = param.point ? { x: param.point.x, y: param.point.y } : null
      }
      const t = param.time as number
      crosshairTime.value = new Date(t * 1000).toLocaleString('zh-CN', { hour12: false })
    })

    // Touch taps have no hover phase, so the chart may omit hoveredObjectId.
    function touchTarget(point: { x: number; y: number }) {
      let nearest = ''
      let distance = 14
      for (const mark of overlays.events.value) {
        const x = chart.timeScale().timeToCoordinate(mark.time as UTCTimestamp)
        if (x == null || Math.abs(x - point.x) > distance) continue
        const bar = candles.value.find(c => c.time === mark.time)
        const top = bar && candles_s.priceToCoordinate(bar.high)
        if (top == null || point.y > top) continue
        const d = Math.hypot(x - point.x, top - 10 - point.y)
        if (d < distance) {
          nearest = 'event:' + mark.id
          distance = d
        }
      }
      for (const rule of overlays.rules.value) {
        const y = candles_s.priceToCoordinate(rule.params.target!)
        if (y != null && Math.abs(y - point.y) < Math.min(distance, 7)) {
          nearest = 'rule:' + rule.id
          distance = Math.abs(y - point.y)
        }
      }
      return nearest
    }

    chart.subscribeClick((param) => {
      const id = String(param.hoveredObjectId ?? (param.point && navigator.maxTouchPoints ? touchTarget(param.point) : ''))
      if (id.startsWith('event:')) {
        resetInteraction()
        overlays.openEvent(id.slice(6))
        return
      }
      if (id.startsWith('rule:')) {
        resetInteraction()
        overlays.openRule(Number(id.slice(5)))
        return
      }
      const d = param.seriesData.get(candles_s) as CandlestickData | undefined
      const candle = candleFromData(d)
      if (!candle) {
        pinnedCandle.value = null
        pinnedPoint.value = null
        return
      }
      if (pinnedCandle.value?.time === candle.time) {
        pinnedCandle.value = null
        pinnedPoint.value = null
        return
      }
      pinnedCandle.value = candle
      pinnedPoint.value = param.point ? { x: param.point.x, y: param.point.y } : null
    })

    chartRef.value = chart
    candleSeries.value = candles_s
    volumeSeries.value = vol
    maSeries.value = lines

    ro = new ResizeObserver(() => {
      if (container.value && chartRef.value) {
        chartRef.value.applyOptions({
          width: container.value.clientWidth,
          height: container.value.clientHeight,
        })
      }
    })
    ro.observe(el)
  }

  function scrollToLatest() {
    chartRef.value?.timeScale().scrollToRealTime()
  }

  function locate(time: number) {
    const scale = chartRef.value?.timeScale()
    const index = candles.value.findIndex(c => c.time === time)
    if (!scale || index < 0) return
    resetInteraction()
    const range = scale.getVisibleLogicalRange()
    const width = range ? range.to - range.from : KLINE_INITIAL_VISIBLE_BARS
    const from = Math.max(0, Math.min(index - width / 2, candles.value.length - width))
    scale.setVisibleLogicalRange({ from, to: from + width })
  }

  watch([candleSeries, overlays.events], ([series, marks]) => {
    if (!series) return
    series.setMarkers(marks.map(m => ({
      id: 'event:' + m.id,
      time: m.time as UTCTimestamp,
      position: 'aboveBar',
      shape: m.selected ? 'arrowDown' : 'circle',
      color: m.selected ? cssVar('--warning', '#f0b90b') : cssVar('--chart-2', '#5b8def'),
      text: m.count > 1 ? String(m.count) : '',
    })))
  }, { flush: 'post' })

  watch([candleSeries, overlays.rules], ([series, rules]) => {
    if (!series) return
    // Price lines share the candle axis formatter. Preserve the target's decimal places.
    let precision = (candles.value.at(-1)?.close ?? 1) < 1 ? 4 : 2
    for (const rule of rules) {
      const [value, exponent = '0'] = String(rule.params.target).split('e')
      const decimals = (value.split('.')[1]?.length ?? 0) - Number(exponent)
      precision = Math.max(precision, Math.min(decimals, 12))
    }
    series.applyOptions({ priceFormat: { type: 'price', precision, minMove: 1 / 10 ** precision } })
    for (const line of priceLines) series.removePriceLine(line)
    priceLines = rules.map(rule => series.createPriceLine({
      id: 'rule:' + rule.id,
      price: rule.params.target!,
      color: cssVar('--accent', '#dbaa6a'),
      lineWidth: 1,
      lineStyle: LineStyle.Dashed,
      title: rule.ruleType === 1 ? '提醒 ≥' : '提醒 ≤',
    }))
  }, { flush: 'post' })

  function clearPinned() {
    pinnedCandle.value = null
    pinnedPoint.value = null
  }

  function setData(data: Candle[], keepRange = false) {
    if (!candleSeries.value || !volumeSeries.value || maSeries.value.length !== MA_LINES.length) return

    const candleData: CandlestickData[] = data.map((c) => ({
      time: c.time as UTCTimestamp,
      open: c.open,
      high: c.high,
      low: c.low,
      close: c.close,
    }))

    const volData: HistogramData[] = data.map((c) => ({
      time: c.time as UTCTimestamp,
      value: c.volume,
      color: c.close >= c.open ? volumeUp : volumeDown,
    }))

    candleSeries.value.setData(candleData)
    volumeSeries.value.setData(volData)
    setMAData(data)

    const chart = chartRef.value
    if (!chart || data.length === 0 || keepRange) return

    const visible = Math.min(KLINE_INITIAL_VISIBLE_BARS, data.length)
    chart.timeScale().setVisibleLogicalRange({
      from: data.length - visible,
      to: data.length,
    })
  }

  function setMAData(data: Candle[]) {
    const closes = data.map((c) => c.close)
    MA_LINES.forEach((line, lineIndex) => {
      const values = ma(closes, line.period)
      const lineData: LineData[] = []
      data.forEach((c, i) => {
        const value = values[i]
        if (value != null) {
          lineData.push({ time: c.time as UTCTimestamp, value })
        }
      })
      maSeries.value[lineIndex]?.setData(lineData)
    })
  }

  watch(
    () => container.value,
    (el) => {
      if (el) {
        buildChart()
        if (candles.value.length) setData(candles.value)
      } else {
        destroyChart()
        resetInteraction()
      }
    },
    { flush: 'post' },
  )

  watch(
    candles,
    (data, prev) => {
      if (!data.length) {
        resetInteraction()
        return
      }
      if (!candleSeries.value) return
      if (pinnedCandle.value && !data.some((c) => c.time === pinnedCandle.value?.time)) {
        pinnedCandle.value = null
        pinnedPoint.value = null
      }
      const canPatch =
        prev &&
        prev.length === data.length &&
        prev.length > 0 &&
        prev[prev.length - 1].time === data[data.length - 1].time
      if (canPatch) {
        const c = data[data.length - 1]
        candleSeries.value!.update({
          time: c.time as UTCTimestamp,
          open: c.open,
          high: c.high,
          low: c.low,
          close: c.close,
        })
        volumeSeries.value!.update({
          time: c.time as UTCTimestamp,
          value: c.volume,
          color: c.close >= c.open ? volumeUp : volumeDown,
        })
        setMAData(data)
        return
      }
      setData(data, !!prev?.length && data[0].time === prev[0].time)
    },
    { deep: true },
  )

  watch(() => display.colors, () => {
    if (!candleSeries.value) return
    candleSeries.value.applyOptions(candleColors())
    volumeSeries.value?.applyOptions({ color: volumeUp })
    setData(candles.value, true)
  })

  themeObserver = new MutationObserver(() => {
    if (!container.value || !chartRef.value) return
    buildChart()
    if (candles.value.length) setData(candles.value)
  })
  themeObserver.observe(document.documentElement, {
    attributes: true,
    attributeFilter: ['data-theme'],
  })

  onUnmounted(() => {
    themeObserver?.disconnect()
    destroyChart()
    resetInteraction()
  })

  return {
    crosshairPrice,
    crosshairTime,
    crosshairCandle,
    detailCandle,
    detailPoint,
    detailPinned,
    clearPinned,
    scrollToLatest,
    locate,
  }
}
