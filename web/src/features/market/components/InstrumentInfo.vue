<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useAuthStore } from '@/features/auth/stores/auth'
import { useDisplayStore } from '@/stores/display'
import { getHoldings } from '@/features/portfolio/api'
import type { HoldingsResult } from '@/features/portfolio/types'
import { formatNumber, formatTime } from '@/utils/format'
import { fetchExpressNews } from '../api/expressNews'
import type { ExpressNewsItem } from '../types/expressNews'
import { useChartStore } from '../stores/chart'
import { holdingFor, newsTag, relatedNews } from '../utils/instrument'

const props = defineProps<{ tab: 'news' | 'holdings' }>()
const chart = useChartStore()
const auth = useAuthStore()
const display = useDisplayStore()
const news = ref<ExpressNewsItem[]>([])
const portfolio = ref<HoldingsResult>()
const holding = computed(() => holdingFor(portfolio.value?.holdings ?? [], chart.kind, chart.instrumentId))
const weight = computed(() => {
  const rows = portfolio.value?.holdings ?? []
  if (!holding.value || rows.some(h => h.missing)) return '—'
  const total = rows.reduce((sum, h) => sum + h.valueUsdt, 0)
  return total > 0 ? (holding.value.valueUsdt * 100 / total).toFixed(2) + '%' : '—'
})
const loading = ref(true)
const error = ref(false)

async function load() {
  loading.value = true
  error.value = false
  try {
    if (props.tab === 'holdings') {
      portfolio.value = await getHoldings(auth.token)
    } else {
      const { kind, instrumentId, displayName } = chart
      const result = await fetchExpressNews({ tag: newsTag(kind, instrumentId) })
      news.value = relatedNews(result.items ?? [], kind, instrumentId, displayName)
    }
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}
onMounted(load)
</script>

<template>
  <p v-if="loading">加载中…</p>
  <p v-else-if="error">加载失败，<button type="button" @click="load">重试</button></p>
  <template v-else-if="tab === 'news'">
    <p v-if="!news.length">最近快讯中没有匹配到相关内容</p>
    <article v-for="item in news" :key="item.id || item.publishTime + item.title">
      <small>{{ formatTime(item.publishTime * 1000).slice(5, 16) }} · {{ item.provider || '快讯' }}</small>
      <strong v-if="item.title">{{ item.title }}</strong>
      <div v-if="item.body !== item.title">{{ item.body }}</div>
      <a v-if="item.thirdUrl && /^https?:\/\//i.test(item.thirdUrl)" :href="item.thirdUrl" target="_blank" rel="noopener noreferrer">原文 ↗</a>
    </article>
  </template>
  <template v-else-if="holding">
    <small>持仓市值 · CNY</small>
    <div class="value">{{ holding.missing ? '—' : display.mask('¥' + formatNumber(holding.valueCny)) }}</div>
    <dl>
      <dt>持仓数量</dt><dd>{{ display.mask(holding.quantity) }}</dd>
      <dt>折合 USDT</dt><dd>{{ holding.missing ? '—' : display.mask(formatNumber(holding.valueUsdt)) }}</dd>
      <dt>组合占比</dt><dd>{{ weight }}</dd>
    </dl>
    <small v-if="holding.missing">暂无有效报价</small>
    <small v-else-if="holding.stale || portfolio?.staleSymbols?.length || portfolio?.rateFallback">报价或汇率可能过期，估值仅供参考</small>
    <small v-if="holding.priceUpdatedAt">报价时间 {{ formatTime(holding.priceUpdatedAt) }}</small>
  </template>
  <p v-else>暂无该标的持仓</p>
</template>

<style scoped>
p, small, dt { color: var(--muted); }
small, strong { display: block; margin-bottom: 6px; font-size: 12px; }
strong { font-size: 14px; }
article { padding-bottom: 12px; line-height: 1.65; }
article + article { padding-top: 12px; border-top: 1px solid var(--line); }
.value { font-size: 22px; font-weight: 650; }
dl { display: grid; grid-template-columns: 1fr auto; gap: 10px; }
dd { text-align: right; margin: 0; }
button, a { border: 0; background: none; color: var(--accent); cursor: pointer; }
</style>
