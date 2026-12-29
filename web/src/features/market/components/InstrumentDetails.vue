<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { Bell, Sparkles } from '@lucide/vue'
import { useAuthStore } from '@/features/auth/stores/auth'
import { formatSignalValue, severityLabel, signalLabel, statusLabel, subtypeLabel } from '@/features/events/labels'
import { formatTime } from '@/utils/format'
import { useInstrumentEvents } from '../composables/useInstrumentEvents'
import { useChartStore } from '../stores/chart'
import { useMarketStore } from '../stores/market'
import InstrumentInfo from './InstrumentInfo.vue'
import PriceAlerts from './PriceAlerts.vue'

const emit = defineEmits<{ locate: [time: number] }>()
const auth = useAuthStore()
const chart = useChartStore()
const market = useMarketStore()
const health = computed(() => market.ingestHealth)
const canEvents = computed(() => chart.kind === 'crypto' && health.value?.event !== 'disabled')
const canHold = computed(() => chart.kind !== 'index' && health.value?.portfolio !== 'disabled')
const canAlert = computed(() => health.value?.alerts !== 'disabled')
const canReview = computed(() => health.value?.ai !== 'disabled')
type Tab = 'events' | 'news' | 'holdings' | 'alerts'
const tab = ref<Tab>(canEvents.value ? 'events' : 'news')
const scroll = ref<HTMLElement>()
const alerts = ref<InstanceType<typeof PriceAlerts>>()
const rules = computed(() => alerts.value?.rules ?? [])
const { events, bars, markers, current, selected, showMarks, loading, error, detail, detailError }
  = useInstrumentEvents(() => canEvents.value)
const signals = computed(() => detail.value?.signals.slice(0, 5).map(s =>
  [s.symbol === 'MARKET' ? '全市场' : '', signalLabel(s.signalType), s.window, formatSignalValue(s)].filter(Boolean).join(' '),
) ?? [])

watch([canEvents, canHold, canAlert], () => {
  if ((tab.value === 'events' && !canEvents.value) || (tab.value === 'holdings' && !canHold.value)
      || (tab.value === 'alerts' && !canAlert.value)) tab.value = 'news'
})
watch(tab, () => { if (scroll.value) scroll.value.scrollTop = 0 }, { flush: 'post' })

async function openEvent(id: string, fromChart = true) {
  const time = bars.value.get(id)
  if (time == null) return
  tab.value = 'events'
  selected.value = id
  if (!fromChart) emit('locate', time)
  await nextTick()
  scroll.value?.querySelector('.event.active')?.scrollIntoView({ block: 'nearest' })
}

watch(bars, times => {
  if (chart.focusEvent && times.has(chart.focusEvent)) {
    void openEvent(chart.focusEvent, false)
    chart.focusEvent = ''
  }
}, { flush: 'post' })

function openRule(id?: number) {
  tab.value = 'alerts'
  alerts.value?.edit(id)
  if (scroll.value) scroll.value.scrollTop = 0
}

function review() {
  const ev = tab.value === 'events' && current.value
  const type = chart.kind === 'crypto' ? '加密现货' : chart.kind === 'alpha' ? '美股合约参考'
    : chart.instrumentId.startsWith('us-') ? '美股现货' : '指数或商品'
  const label = chart.displayName === chart.instrumentId ? chart.displayName : chart.displayName + ' ' + chart.instrumentId
  const focus = label + '（' + type + '，K 线周期 ' + chart.interval + '）'
  const evidence = signals.value.length ? signals.value.join('、') + '。' : ''
  const prompt = ev
    ? '复盘 ' + focus + ' 在 ' + formatTime(ev.startTime * 1000) + '（' + Intl.DateTimeFormat().resolvedOptions().timeZone
      + '）的' + subtypeLabel(ev.subType) + '。' + evidence + '结合当时的 K 线和相关快讯，区分事实与推测，缺少历史数据请说明。'
    : '复盘 ' + focus + '，结合最新报价、走势和相关快讯说明风险和数据时间。'
  chart.reviewRequest = { prompt, event: !!ev }
}

defineExpose({ markers, rules, openEvent, openRule })
</script>

<template>
  <aside class="instrument" aria-label="标的详情">
    <nav class="tabs" aria-label="详情内容">
      <button v-if="canEvents" type="button" :aria-pressed="tab === 'events'" @click="tab = 'events'">
        异动 <span v-if="events.length">{{ events.length }}</span>
      </button>
      <button type="button" :aria-pressed="tab === 'news'" @click="tab = 'news'">快讯</button>
      <button v-if="canHold" type="button" :aria-pressed="tab === 'holdings'" @click="tab = 'holdings'">持仓</button>
      <button v-if="rules.length || tab === 'alerts'" type="button" :aria-pressed="tab === 'alerts'" @click="openRule()">
        提醒 <span v-if="rules.length">{{ rules.length }}</span>
      </button>
    </nav>

    <div ref="scroll" class="detail-scroll">
      <template v-if="tab === 'events'">
        <div v-if="loading || chart.loading && !chart.candles.length" class="hint">加载中…</div>
        <div v-else-if="error" class="hint">{{ error }}</div>
        <div v-else-if="!events.length" class="hint">{{ chart.candles.length ? '当前 K 线范围内暂无相关异动' : '暂无可匹配的 K 线' }}</div>
        <label v-if="events.length" class="show-marks">
          <input v-model="showMarks" type="checkbox"> 图上显示异动{{ events.length === 50 ? '（最近 50 条）' : '' }}
        </label>
        <button v-for="ev in events" :key="ev.id" type="button" class="event"
          :class="{ active: ev.id === selected }" :aria-pressed="ev.id === selected" @click="openEvent(ev.id, false)">
          <small>{{ formatTime(ev.startTime * 1000).slice(5, 16) }} · {{ severityLabel(ev.severity) }} · {{ statusLabel(ev.status) }}</small>
          <strong>{{ ev.title || subtypeLabel(ev.subType) }}</strong>
          <span v-if="ev.description">{{ ev.description }}</span>
          <template v-if="ev.id === selected">
            <span v-if="detailError">信号详情暂不可用</span>
            <span v-else-if="!detail">读取信号中…</span>
            <span v-for="(s, index) in signals" :key="index">{{ s }}</span>
          </template>
        </button>
      </template>
      <div v-else-if="tab !== 'news' && !auth.isLoggedIn" class="hint">
        <RouterLink :to="{ name: 'login', query: { redirect: '/' } }" @click="chart.close()">登录</RouterLink>
        后{{ tab === 'alerts' ? '设置价格提醒' : '查看个人持仓' }}
      </div>
      <InstrumentInfo v-else-if="tab === 'news' || tab === 'holdings'" :key="tab === 'holdings' ? auth.user?.id : tab" :tab="tab" />
      <PriceAlerts v-if="canAlert && auth.isLoggedIn" v-show="tab === 'alerts'" ref="alerts" />
    </div>

    <div v-if="tab !== 'alerts' && (canAlert || canReview)" class="actions">
      <button v-if="canAlert" type="button" @click="openRule()"><Bell :size="15" />设提醒</button>
      <button v-if="canReview" type="button" class="review" :disabled="tab === 'events' && !!current && !detail && !detailError" @click="review()">
        <Sparkles :size="15" />{{ tab === 'events' && current ? '复盘异动' : '观澜复盘' }}
      </button>
    </div>
  </aside>
</template>

<style scoped>
.instrument {
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  border-left: 1px solid var(--line);
  color: var(--text);
  font-size: 13px;
  text-align: left;
}
button { color: var(--muted); border: 0; background: none; font: inherit; cursor: pointer; }
.tabs { display: flex; gap: 16px; padding: 0 14px; border-bottom: 1px solid var(--line); }
.tabs button { padding: 12px 0; border-bottom: 2px solid transparent; }
.tabs button[aria-pressed=true] { color: var(--accent); border-bottom-color: currentColor; font-weight: 600; }
.tabs span { font-size: 11px; }
.detail-scroll { flex: 1; min-height: 0; padding: 12px; overflow-y: auto; overflow-wrap: anywhere; overscroll-behavior: contain; }
.hint { color: var(--muted); padding: 8px 2px; }
a { color: var(--accent); }
.show-marks { display: flex; align-items: center; gap: 5px; color: var(--muted); font-size: 12px; cursor: pointer; margin-bottom: 8px; }
.show-marks input { margin: 0; accent-color: var(--accent); }
.event { width: 100%; display: grid; gap: 5px; text-align: left; padding: 10px; border-radius: 8px; border: 1px solid transparent; line-height: 1.5; }
.event + .event { margin-top: 5px; }
.event:hover { background: var(--hover); }
.event.active { background: color-mix(in srgb, var(--chart-2) 9%, transparent); border-color: color-mix(in srgb, var(--chart-2) 45%, transparent); }
.event small, .event span { font-size: 12px; }
.event strong { color: var(--text); font-size: 14px; }
.actions { padding: 10px 12px; display: flex; gap: 8px; border-top: 1px solid var(--line); }
.actions button { display: flex; align-items: center; justify-content: center; gap: 6px; color: var(--text); border: 1px solid var(--line); border-radius: 8px; flex: 1; min-height: 38px; }
.actions .review { background: var(--accent); color: var(--btn-fg-on-accent); border-color: var(--accent); font-weight: 600; }
@media (max-width: 899px) {
  .instrument { border-left: 0; border-top: 1px solid var(--line); }
  .tabs { gap: 21px; }
  .tabs button { padding: 10px 0; }
  .detail-scroll { padding: 8px 12px; }
  .actions { padding-bottom: max(10px, env(safe-area-inset-bottom)); }
}
</style>
