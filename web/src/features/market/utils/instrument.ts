import type { AlertAssetType, AlertRule } from '@/features/alerts/types'
import type { MarketEventSummary } from '@/features/events/types'
import type { HoldingView } from '@/features/portfolio/types'
import type { Candle, KlineInterval } from '../types/chart'
import type { ExpressNewsItem, ExpressNewsTag } from '../types/expressNews'

export type InstrumentKind = 'crypto' | 'index' | 'alpha'

export function baseId(kind: InstrumentKind, id: string) {
  if (kind === 'crypto') return id.toUpperCase().replace(/USDT$/, '')
  if (kind === 'alpha') return id.toLowerCase().replace(/on$/, '')
  return id.toLowerCase()
}

export function priceRules(rules: AlertRule[], kind: InstrumentKind, id: string) {
  const asset: AlertAssetType = kind === 'crypto' ? 'spot' : kind
  // The rules endpoint uses LIKE. Never show another instrument's line or edit its rule.
  return rules.filter(rule => rule.assetType === asset && rule.status === 'active'
    && baseId(kind, rule.symbol) === baseId(kind, id)
    && (rule.ruleType === 1 || rule.ruleType === 2) && (rule.params.target ?? 0) > 0)
}

export function holdingFor(rows: HoldingView[], kind: InstrumentKind, id: string) {
  return rows.find(h => h.assetType === kind && baseId(kind, h.symbol) === baseId(kind, id))
}

const seconds: Record<KlineInterval, number> = {
  '1m': 60, '5m': 300, '15m': 900, '1h': 3600, '4h': 14400, '1d': 86400, '1w': 604800,
}

export interface EventMark {
  time: number
  id: string
  count: number
  selected: boolean
}

// Use actual candle opens, including the provider's week boundary. Never bridge missing candles.
export function eventBars(events: MarketEventSummary[], candles: Candle[], interval: KlineInterval) {
  const result = new Map<string, number>()
  const step = seconds[interval]
  const start = candles[0]?.time
  if (start == null) return result
  const times = new Set(candles.map(c => c.time))
  for (const ev of events) {
    const time = start + Math.floor((ev.startTime - start) / step) * step
    if (times.has(time)) result.set(ev.id, time)
  }
  return result
}

export function eventMarks(bars: Map<string, number>, selected: string): EventMark[] {
  const groups = new Map<number, EventMark>()
  for (const [id, time] of bars) {
    const mark = groups.get(time) ?? { time, id, count: 0, selected: false }
    mark.count++
    if (id === selected) {
      mark.id = id
      mark.selected = true
    }
    groups.set(time, mark)
  }
  return [...groups.values()].sort((a, b) => a.time - b.time)
}

const aliases: Record<string, string[]> = {
  BTC: ['比特币', 'Bitcoin'], ETH: ['以太坊', 'Ethereum'], SOL: ['Solana'],
  BNB: ['币安币'], LTC: ['莱特币'], FIL: ['Filecoin'],
  IXIC: ['纳斯达克综合指数', '纳指'], GSPC: ['标普500'], DJI: ['道琼斯', '道指'],
  HSI: ['恒生指数', '恒指'], SH000001: ['上证指数', '沪指'], SZ399001: ['深证成指'],
}

export function newsTag(kind: InstrumentKind, id: string): ExpressNewsTag {
  if (kind === 'crypto') return '币圈'
  if (kind === 'alpha' || /^(us-|dji$|ixic$|gspc$)/i.test(id)) return '美股'
  if (id === 'hsi') return '港股'
  if (/^(sh|sz)\d+$/i.test(id)) return 'A股'
  return ''
}

export function relatedNews(rows: ExpressNewsItem[], kind: InstrumentKind, id: string, name: string) {
  const ticker = baseId(kind, id).replace(/^us-/, '').toUpperCase()
  const terms = [ticker, name, ...(aliases[ticker] ?? [])].filter(Boolean).map(t => t.toUpperCase())
  if (kind === 'crypto') terms.push(ticker + 'USDT')
  const seen = new Set<string>()
  return rows.filter(row => {
    const key = row.id || row.publishTime + row.title
    if (seen.has(key)) return false
    const entity = row.entities?.some(e => {
      if (newsTag(kind, id) === '美股' && e.market && !/^(us|美股)$/i.test(e.market)) return false
      return terms.includes(e.code.toUpperCase().replace(/^(S_US|US-|US:)/, '')) || terms.includes(e.name.toUpperCase())
    })
    const text = (row.title + ' ' + row.body).toUpperCase()
    const words = text.split(/[^A-Z0-9]+/)
    if (!entity && !terms.some(t => /^[A-Z0-9]+$/.test(t) ? words.includes(t) : text.includes(t))) return false
    seen.add(key)
    return true
  })
}
