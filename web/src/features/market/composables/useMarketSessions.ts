import { onMounted, onUnmounted, shallowRef } from 'vue'
import type { MarketCode } from '../types/marketCenter'

export const stateLabels = { open: '交易中', break: '午休', closed: '休市', unknown: '日历待更新' }
export const nextLabels = { open: '开盘', pause: '午休', resume: '午后开盘', close: '收盘' }
export interface MarketSession {
  state: keyof typeof stateLabels
  next?: keyof typeof nextLabels
  at?: number
}
export interface MarketClock {
  sessions: Record<MarketCode, MarketSession>
  offset: number
}

// IndexGrid ticks locally. Recalibrate hourly, at the next boundary or on resume.
export function useMarketSessions() {
  const clock = shallowRef<MarketClock>()
  let timer: ReturnType<typeof setTimeout>
  let request: AbortController | undefined

  async function refresh() {
    clearTimeout(timer)
    request?.abort()
    const controller = new AbortController()
    request = controller
    const timeout = setTimeout(() => controller.abort(), 10_000)
    const start = Date.now()
    try {
      const res = await fetch('/api/v1/market/sessions', { signal: controller.signal })
      if (!res.ok) throw new Error('Market sessions unavailable')
      const { serverTime, sessions }: { serverTime: number; sessions: MarketClock['sessions'] } = await res.json()
      if (request !== controller) return
      if (!Number.isFinite(serverTime) || !sessions?.ab || !sessions.hk || !sessions.us) {
        throw new Error('Invalid market sessions')
      }
      const offset = serverTime - (start + Date.now()) / 2
      const next = Math.min(...Object.values(sessions).map(s => s.at ?? Infinity))
      clock.value = { sessions, offset }
      const delay = Math.min(3_600_000, next - Date.now() - offset)
      timer = setTimeout(refresh, Math.max(1000, delay + 100))
    } catch {
      if (request !== controller) return
      clock.value = undefined
      timer = setTimeout(refresh, 30_000)
    } finally {
      clearTimeout(timeout)
    }
  }

  function resume() {
    if (document.visibilityState === 'visible') void refresh()
  }
  onMounted(() => {
    void refresh()
    document.addEventListener('visibilitychange', resume)
  })
  onUnmounted(() => {
    document.removeEventListener('visibilitychange', resume)
    clearTimeout(timer)
    request?.abort()
    request = undefined
  })
  return clock
}
