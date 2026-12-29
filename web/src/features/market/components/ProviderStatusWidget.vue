<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { CalendarDays, Newspaper, SlidersHorizontal } from '@lucide/vue'
import DisplayPreferences from '@/components/DisplayPreferences.vue'
import CalendarDrawer from './CalendarDrawer.vue'
import BriefingDrawer from '@/features/briefing/BriefingDrawer.vue'
import { briefing } from '@/features/briefing/api'
import { useRouter } from 'vue-router'
import { useAuthStore } from '@/features/auth/stores/auth'
import { useProviderStore } from '@/features/market/stores/providers'
import { useThemeStore } from '@/stores/theme'
import { useMarketStore } from '@/features/market/stores/market'
import EventPanel from '@/features/events/components/EventPanel.vue'
import type { ProviderHealth, ProviderState } from '@/features/market/types/providers'

const store = useProviderStore()
const marketStore = useMarketStore()
const themeStore = useThemeStore()
const auth = useAuthStore()
const router = useRouter()
const open = ref(false)
const eventsOpen = ref(false)
const preferencesOpen = ref(false)
const calendarTimes = ref<number[]>()
const calendarEnabled = computed(() => (marketStore.ingestHealth?.ingest?.calendar ?? 'disabled') !== 'disabled')
const briefingOpen = ref(false)
const briefingEnabled = computed(() => marketStore.ingestHealth?.briefing === 'enabled')
const unread = ref(0)

watch([briefingEnabled, () => auth.token], ([enabled, token], _, onCleanup) => {
  unread.value = 0
  briefingOpen.value = false
  if (!enabled || !token) return
  let active = true
  async function refresh() {
    try {
      const result = await briefing.unread(token)
      if (active) unread.value = result.count
    } catch { /* Try again on the next poll. */ }
  }
  void refresh()
  const timer = setInterval(refresh, 60000)
  onCleanup(() => { active = false; clearInterval(timer) })
}, { immediate: true })

const eventsEnabled = computed(() => marketStore.ingestHealth?.event !== 'disabled')

const statusText: Record<ProviderState, string> = {
  healthy: '正常',
  stale: '延迟',
  circuit_open: '熔断中',
  unavailable: '不可用',
  standby: '待命',
  disabled: '已关闭',
  degraded: '降级',
}

const roleText: Record<string, string> = {
  primary: '主用',
  fallback: '备用',
  auxiliary: '辅助',
}

const categoryText: Record<string, string> = {
  crypto: '实时行情',
  index: '指数行情',
  forex: '汇率',
  macro: '宏观指标',
  derivatives: '衍生品',
  alpha: '美股参考',
  market: '行情中心',
  news: '财经快讯',
  calendar: '财经日历',
  other: '其他',
}

const summaryText = computed(() => {
  const overall = store.overall
  if (!overall) return store.loading ? '数据源：加载中' : '数据源：--'
  const abnormal = store.abnormalCount
  const suffix = abnormal > 0 ? ` · ${abnormal} 个异常` : ''
  return `数据源：${overall.healthy}/${overall.total} 正常${suffix}`
})

const updatedAtLabel = computed(() => {
  const ts = store.overall?.updated_at
  if (!ts) return '--'
  return new Date(ts * 1000).toLocaleTimeString('zh-CN', { hour12: false })
})

const overallStatusLabel = computed(() => {
  const state = store.overall?.status ?? 'unavailable'
  return statusText[state] ?? state
})

const themeLabel = computed(() => (themeStore.mode === 'dark' ? '切换浅色模式' : '切换深色模式'))
const userLabel = computed(() => (auth.isLoggedIn ? '打开用户中心' : '登录用户中心'))

function goUserCenter() {
  void router.push(auth.isLoggedIn ? '/user' : '/login')
}

function latencyLabel(ms: number) {
  return ms > 0 ? `${ms}ms` : '-'
}

function agoLabel(seconds: number, fallbackTs: number) {
  if (!fallbackTs) return '-'
  const sec = seconds > 0 ? seconds : Math.max(0, Math.floor(Date.now() / 1000 - fallbackTs))
  if (sec < 60) return `${sec}秒前`
  const min = Math.floor(sec / 60)
  if (min < 60) return `${min}分钟前`
  const hour = Math.floor(min / 60)
  return `${hour}小时前`
}

function usageLabel(row: ProviderHealth) {
  const role = roleText[row.role] ?? row.role
  if (row.current_used) return `${role} · 当前使用`
  return role || '-'
}

function categoryLabel(category: string) {
  return categoryText[category] ?? category
}

function togglePanel() {
  eventsOpen.value = false
  open.value = !open.value
  if (open.value) void store.refresh()
}

function toggleEvents() {
  open.value = false
  eventsOpen.value = !eventsOpen.value
}

function openCalendar(times: number[] = []) {
  open.value = eventsOpen.value = briefingOpen.value = false
  calendarTimes.value = times
}
</script>

<template>
  <aside class="provider-dock" aria-label="页面工具">
    <div class="dock-rail">
      <button
        type="button"
        class="dock-btn provider-trigger"
        :class="[store.overall?.status ?? 'unavailable', { active: open }]"
        :aria-label="summaryText"
        @click="togglePanel"
      >
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path d="M4 7h11" />
          <path d="M4 12h16" />
          <path d="M4 17h11" />
        </svg>
      </button>
      <button
        v-if="eventsEnabled"
        type="button"
        class="dock-btn event-trigger"
        :class="{ active: eventsOpen }"
        aria-label="市场异动"
        title="市场异动"
        @click="toggleEvents"
      >
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path d="M13 2v8h6l-8 12v-8H5l8-12Z" />
        </svg>
      </button>
      <button v-if="calendarEnabled" type="button" class="dock-btn" :class="{ active: !!calendarTimes }"
        aria-label="财经日历" title="财经日历" @click="openCalendar()">
        <CalendarDays />
      </button>
      <button v-if="briefingEnabled" type="button" class="dock-btn" :class="{ active: briefingOpen }"
        :aria-label="unread ? '观澜日报，' + unread + ' 期未读' : '观澜日报'" title="观澜日报"
        @click="open = eventsOpen = false; briefingOpen = true">
        <Newspaper />
        <span v-if="unread" class="unread">{{ unread > 99 ? '99+' : unread }}</span>
      </button>
      <button type="button" class="dock-btn user-trigger" :aria-label="userLabel" @click="goUserCenter">
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <circle cx="12" cy="8" r="3.2" />
          <path d="M5.5 19.2c1.6-3.2 4-4.8 6.5-4.8s4.9 1.6 6.5 4.8" />
        </svg>
      </button>
      <button type="button" class="dock-btn" aria-label="显示偏好" title="显示偏好"
        @click="open = eventsOpen = false; preferencesOpen = true">
        <SlidersHorizontal />
      </button>
      <DisplayPreferences v-if="preferencesOpen" @close="preferencesOpen = false" />
      <button type="button" class="dock-btn theme-trigger" :aria-label="themeLabel" @click="themeStore.toggle">
        <svg v-if="themeStore.mode === 'dark'" viewBox="0 0 24 24" aria-hidden="true">
          <circle cx="12" cy="12" r="4" />
          <path d="M12 2v2" />
          <path d="M12 20v2" />
          <path d="m4.93 4.93 1.41 1.41" />
          <path d="m17.66 17.66 1.41 1.41" />
          <path d="M2 12h2" />
          <path d="M20 12h2" />
          <path d="m6.34 17.66-1.41 1.41" />
          <path d="m19.07 4.93-1.41 1.41" />
        </svg>
        <svg v-else viewBox="0 0 24 24" aria-hidden="true">
          <path d="M20.4 14.4A7.6 7.6 0 0 1 9.6 3.6 8.4 8.4 0 1 0 20.4 14.4Z" />
        </svg>
      </button>
    </div>

    <div v-if="open" class="provider-panel">
      <header class="provider-panel-head">
        <div>
          <h2>数据源健康度</h2>
          <p>
            整体状态：{{ overallStatusLabel }}
            <span v-if="store.overall">
              · 平均延迟 {{ store.overall.avg_latency_ms }}ms · 最后更新 {{ updatedAtLabel }}
            </span>
          </p>
        </div>
        <button type="button" class="icon-btn" aria-label="关闭数据源状态" @click="open = false">
          ×
        </button>
      </header>

      <p v-if="store.lastError" class="provider-error">{{ store.lastError }}</p>

      <section v-for="group in store.groups" :key="group.category" class="provider-group">
        <h3>{{ group.label }}</h3>
        <div class="provider-table-scroll">
          <div class="provider-table">
            <div class="provider-row provider-row-head">
              <span>数据源</span>
              <span>状态</span>
              <span>延迟</span>
              <span>最近成功</span>
              <span>失败</span>
              <span>当前用途</span>
            </div>
            <div v-for="row in group.rows" :key="row.name" class="provider-row">
              <span class="provider-name">
                <strong>{{ row.label }}</strong>
                <small>{{ categoryLabel(row.category) }}</small>
              </span>
              <span class="state-pill" :class="row.status">{{ statusText[row.status] ?? row.status }}</span>
              <span>{{ latencyLabel(row.latency_ms) }}</span>
              <span>{{ agoLabel(row.stale_seconds, row.last_success_at) }}</span>
              <span>{{ row.fail_count }}</span>
              <span class="usage-text">{{ usageLabel(row) }}</span>
            </div>
          </div>
        </div>
      </section>
    </div>

    <EventPanel :open="eventsOpen" @close="eventsOpen = false" />
    <CalendarDrawer v-if="calendarEnabled && calendarTimes" :initial-times="calendarTimes" @close="calendarTimes = undefined" />
    <BriefingDrawer v-if="briefingOpen" @close="briefingOpen = false" @calendar="openCalendar" @read="unread = Math.max(0, unread - 1)" />
  </aside>
</template>

<style scoped>
.provider-dock {
  position: fixed;
  top: 36vh;
  right: 0;
  z-index: 50;
  pointer-events: none;
}

.dock-rail {
  display: grid;
  width: 40px;
  max-height: 62vh;
  border: 1px solid color-mix(in srgb, var(--line) 55%, transparent);
  border-right: 0;
  border-radius: 7px 0 0 7px;
  overflow: hidden auto;
  background: var(--dock-bg);
  box-shadow: 0 12px 28px var(--shadow);
  backdrop-filter: blur(8px);
  pointer-events: auto;
}

.dock-btn {
  position: relative;
  display: grid;
  place-items: center;
  width: 40px;
  height: 44px;
  border: 0;
  border-bottom: 1px solid color-mix(in srgb, var(--line) 55%, transparent);
  background: var(--dock-btn);
  color: var(--dock-icon);
  cursor: pointer;
}

.dock-btn:last-child {
  border-bottom: 0;
}

.unread {
  position: absolute;
  top: 2px;
  right: 2px;
  font-size: 10px;
  min-width: 14px;
  line-height: 14px;
  background: var(--danger);
  border-radius: 10px;
  color: white;
}

.dock-btn:hover,
.dock-btn.active {
  background: var(--dock-btn-active);
  color: var(--text-strong);
}

.dock-btn svg {
  width: 23px;
  height: 23px;
  fill: none;
  stroke: currentColor;
  stroke-width: 2.2;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.provider-trigger {
  align-items: center;
}

.event-trigger svg {
  fill: none;
  stroke: currentColor;
  stroke-width: 2.2;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.provider-panel {
  position: fixed;
  top: 16px;
  right: 62px;
  width: min(720px, calc(100vw - 84px));
  max-height: min(72vh, 680px);
  overflow-y: auto;
  overflow-x: hidden;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--panel);
  box-shadow: 0 18px 40px var(--shadow);
  padding: 12px;
  text-align: left;
  pointer-events: auto;
}

.provider-panel-head {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  align-items: flex-start;
  padding-bottom: 10px;
  border-bottom: 1px solid var(--line);
}

.provider-panel-head h2 {
  margin: 0 0 4px;
  font-size: 16px;
}

.provider-panel-head p {
  margin: 0;
  font-size: 12px;
  color: var(--muted);
}

.icon-btn {
  width: 28px;
  height: 28px;
  border: 1px solid var(--line);
  border-radius: 6px;
  background: var(--card);
  color: var(--muted);
  font-size: 18px;
  line-height: 1;
  cursor: pointer;
}

.provider-error {
  color: var(--danger);
  font-size: 12px;
}

.provider-group {
  margin-top: 12px;
}

.provider-group h3 {
  margin: 0 0 8px;
  font-size: 13px;
  color: var(--coin);
}

.provider-table-scroll {
  width: 100%;
  overflow-x: auto;
  overflow-y: hidden;
  -webkit-overflow-scrolling: touch;
  scrollbar-width: thin;
}

.provider-table {
  display: grid;
  gap: 1px;
  min-width: 640px;
  border: 1px solid var(--line);
  border-radius: 8px;
  overflow: hidden;
  background: var(--line);
}

.provider-row {
  display: grid;
  grid-template-columns: minmax(116px, 1.5fr) 74px 62px 84px 44px minmax(92px, 1fr);
  gap: 8px;
  align-items: center;
  min-height: 42px;
  background: var(--panel-soft);
  padding: 7px 9px;
  font-size: 12px;
  color: var(--text);
}

.provider-row-head {
  min-height: 34px;
  background: var(--card);
  color: var(--muted);
  font-size: 11px;
}

.provider-name {
  display: grid;
  gap: 2px;
  min-width: 0;
}

.provider-name strong,
.usage-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.provider-name small {
  color: var(--muted);
}

.state-pill {
  justify-self: start;
  border-radius: var(--radius-pill);
  padding: 3px 6px;
  color: var(--bg);
  background: var(--muted);
  font-size: 11px;
}

.state-pill.healthy {
  background: var(--ok);
  color: #fff;
}

.state-pill.stale,
.state-pill.degraded {
  background: var(--warning);
  color: #111;
}

.state-pill.circuit_open,
.state-pill.unavailable {
  background: var(--danger);
  color: #fff;
}

.state-pill.standby {
  color: var(--text);
  background: var(--muted-2);
}

.state-pill.disabled {
  color: var(--text);
  background: var(--muted-2);
}

@media (max-width: 680px) {
  .provider-dock {
    top: auto;
    right: 0;
    bottom: 72px;
    transform: none;
  }

  .dock-rail,
  .dock-btn {
    width: 38px;
  }

  .dock-btn {
    height: 42px;
  }

  .provider-panel {
    position: fixed;
    inset: auto 10px 10px;
    width: auto;
    max-height: 78vh;
  }

  .provider-table {
    border-radius: 7px;
    scroll-snap-type: x proximity;
  }

  .provider-row {
    grid-template-columns: minmax(136px, 1.5fr) 74px 62px 84px 44px minmax(116px, 1fr);
    gap: 6px;
    min-width: 640px;
  }
}
</style>
