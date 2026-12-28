import { describe, expect, it } from 'vitest'
import type { AlertRule } from '@/features/alerts/types'
import type { MarketEventSummary } from '@/features/events/types'
import type { HoldingView } from '@/features/portfolio/types'
import type { Candle } from '../types/chart'
import type { ExpressNewsItem } from '../types/expressNews'
import { eventBars, eventMarks, holdingFor, newsTag, priceRules, relatedNews } from './instrument'

describe('instrument details', () => {
  const event = (id: string, startTime: number) => ({ id, startTime }) as MarketEventSummary
  const candle = (time: number) => ({ time }) as Candle

  it('uses actual bar starts, excludes gaps and groups simultaneous events in chart order', () => {
    const bars = eventBars([
      event('after', 340), event('last', 339), event('gap', 220), event('before', 99),
      event('b', 159), event('a', 100),
    ], [candle(100), candle(160), candle(280)], '1m')
    expect(eventMarks(bars, 'a')).toEqual([
      { time: 100, id: 'a', count: 2, selected: true },
      { time: 280, id: 'last', count: 1, selected: false },
    ])
    expect(eventBars([event('a', 100)], [], '1m').size).toBe(0)
  })

  it('regroups when switching periods, including week opens offset from Unix epoch', () => {
    const events = [event('a', 345610), event('b', 345901)]
    const bars = [candle(345600), candle(345900)]
    expect(eventMarks(eventBars(events, bars, '5m'), '')).toHaveLength(2)
    expect(eventMarks(eventBars(events, [bars[0]], '1w'), '')[0].count).toBe(2)
  })

  it('isolates price rules after a partial symbol search and respects legacy IDs', () => {
    const rule = (symbol: string, assetType = 'spot', ruleType = 1, status = 'active') =>
      ({ symbol, assetType, ruleType, status, params: { target: 100 } }) as AlertRule
    const rows = [rule('BTCUSDT'), rule('WBTCUSDT'), rule('BTC', 'spot', 3), rule('BTC', 'spot', 2, 'disabled'),
      rule('qqqon', 'alpha', 2), rule('us-qqq', 'index')]
    expect(priceRules(rows, 'crypto', 'BTC')).toEqual([rows[0]])
    expect(priceRules(rows, 'alpha', 'qqq')).toEqual([rows[4]])
    expect(priceRules(rows, 'index', 'us-qqq')).toEqual([rows[5]])
    const holdings = [{ symbol: 'qqqon', assetType: 'alpha' }] as HoldingView[]
    expect(holdingFor(holdings, 'alpha', 'qqq')).toBe(holdings[0])
    expect(holdingFor(holdings, 'index', 'us-qqq')).toBeUndefined()
  })

  it('matches entities and complete symbols, deduplicates and skips unrelated stories', () => {
    const rows = ['WBTC', 'BTCUSDT', '比特币', 'btc 涨幅', 'ETH'].map(title =>
      ({ id: title, title, body: '' }) as ExpressNewsItem)
    expect(relatedNews([...rows, rows[1]], 'crypto', 'BTC', 'BTC')).toEqual(rows.slice(1, 4))
    expect(relatedNews(rows, 'crypto', 'SOL', 'SOL')).toEqual([])
    const item = { ...rows[0], entities: [{ market: 'us', code: 'S_USQQQ', name: '' }] }
    expect(relatedNews([item], 'alpha', 'qqqon', '纳指ETF')).toEqual([item])
    expect(newsTag('index', 'us-qqq')).toBe('美股')
    expect(newsTag('index', 'hsi')).toBe('港股')
  })
})
