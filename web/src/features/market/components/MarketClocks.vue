<script setup lang="ts">
import { computed } from 'vue'
import { MARKET_TABS } from '../types/marketCenter'
import { nextLabels, stateLabels, type MarketClock } from '../composables/useMarketSessions'

const props = defineProps<{ clock: MarketClock; now: number }>()
const beijing = new Intl.DateTimeFormat('zh-CN', {
  timeZone: 'Asia/Shanghai', hour: '2-digit', minute: '2-digit', hourCycle: 'h23',
})
const date = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', month: 'numeric', day: 'numeric' })
const day = (ms: number) => Math.floor((ms + 8 * 3600_000) / 86_400_000)
const two = (n: number) => String(n).padStart(2, '0')

const rows = computed(() => {
  const now = props.now + props.clock.offset
  return MARKET_TABS.map(({ value, label }) => {
    const { state, at, next } = props.clock.sessions[value]
    if (!at || !next || at <= now) {
      return { label, status: state === 'unknown' ? stateLabels.unknown : '更新中', countdown: '—' }
    }
    const seconds = Math.ceil((at - now) / 1000)
    const h = Math.floor(seconds / 3600)
    const m = two(Math.floor(seconds / 60) % 60)
    const countdown = h >= 24 ? `${Math.floor(h / 24)}天 ${two(h % 24)}:${m}` : `${two(h)}:${m}:${two(seconds % 60)}`
    const days = day(at) - day(now)
    const prefix = days === 0 ? '' : days === 1 ? '明日 ' : date.format(at) + ' '
    return {
      label, status: stateLabels[state], countdown,
      soon: (next === 'open' || next === 'resume') && seconds <= 1800,
      detail: prefix + beijing.format(at) + ' ' + nextLabels[next],
    }
  })
})
</script>

<template>
  <div class="clocks" aria-label="常规交易时段倒计时（北京时间）">
    <div v-for="row in rows" :key="row.label" :class="{ soon: row.soon }">
      <div><b>{{ row.label }}</b> {{ row.status }}</div>
      <strong>{{ row.countdown }}</strong>
      <span>{{ row.detail }}</span>
    </div>
  </div>
</template>

<style scoped>
.clocks {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  padding: 10px 0;
  margin: 3px 0 10px;
  background: var(--card-soft);
  border: 1px solid var(--line);
  border-radius: var(--radius);
  text-align: center;
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  line-height: 1.5;
  color: var(--muted);
}
.clocks > div + div { border-left: 1px solid var(--line); }
b { font-size: 12px; color: var(--text); margin-right: 3px; }
strong { display: block; font-size: clamp(14px, 4vw, 17px); font-weight: 600; color: var(--text-strong); }
.soon strong { color: var(--coin); }
</style>
