<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, reactive, ref } from 'vue'
import { CalendarDays, ChevronDown, ChevronUp, X } from '@lucide/vue'

interface CalendarEvent {
  time: number
  title: string
  importance: number
  indicators: { name: string; previous: string; forecast: string; actual: string }[]
}

interface CalendarData {
  events: CalendarEvent[]
  fetchedAt: number
  weekFetchedAt: number
  stale: boolean
  weekStale: boolean
}

type Edge = 'before' | 'after'
const props = defineProps<{ initialTimes?: number[] }>()
const emit = defineEmits<{ close: [] }>()
const dialog = ref<HTMLDialogElement>()
const list = ref<HTMLElement>()
const data = ref<CalendarData>()
const error = ref(false)
const pages = reactive<Record<Edge, 'idle' | 'loading' | 'failed'>>({ before: 'idle', after: 'idle' })
const days = reactive(new Map<number, CalendarEvent[]>())
const now = ref(Date.now() / 1000)
const day = (ts: number) => Math.floor((ts + 8 * 3600) / 86400)
const today = computed(() => day(now.value))
const iso = (d: number) => new Date(d * 86400000).toISOString().slice(0, 10)
const stamp = (ts: number) => new Date((ts + 8 * 3600) * 1000).toISOString().slice(5, 16).replace('T', ' ')
const clock = (ts: number) => stamp(ts).slice(-5)
const dayLabel = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', month: 'long', day: 'numeric', weekday: 'short' })
const groups = computed(() => Array.from(days, ([date, rows]) => ({
  date, rows, label: dayLabel.format(date * 86400000),
})).sort((a, b) => a.date - b.date))
// Keep empty days in the paging window, but never render their headings.
const visibleGroups = computed(() => groups.value.filter(group => group.rows.length))

function status(event: CalendarEvent) {
  if (event.indicators.every(i => i.actual)) return '已公布'
  if (event.indicators.some(i => i.actual)) return '部分公布'
  const minutes = Math.ceil((event.time - now.value) / 60)
  if (minutes <= 0) return '等待数据'
  return minutes <= 60 ? minutes + ' 分钟后' : '待公布'
}

let lastTop = 0
function jumpTo(date: number) {
  const el = list.value
  const group = visibleGroups.value.find(g => g.date >= date) ?? visibleGroups.value.at(-1)
  if (!group) return
  const target = el?.querySelector<HTMLElement>('[data-day="' + group.date + '"]')
  if (!el || !target) return
  el.scrollTop = target.offsetTop
  lastTop = el.scrollTop
}

// Keep the first visible date stationary when prepending a week or polling.
async function merge(start: number, count: number, events: CalendarEvent[], live: boolean) {
  const el = list.value
  const anchor = el && Array.from(el.querySelectorAll<HTMLElement>('[data-day]'))
    .find(node => node.offsetTop + node.offsetHeight > el.scrollTop)
  const top = anchor?.offsetTop ?? 0
  const batch = new Map<number, CalendarEvent[]>()
  for (let i = 0; i < count; i++) batch.set(start + i, [])
  for (const event of events) batch.get(day(event.time))?.push(event)
  for (const [date, rows] of batch) {
    if (live || !days.has(date)) days.set(date, rows)
  }
  await nextTick()
  if (el && anchor?.isConnected && anchor.offsetTop !== top) {
    el.scrollTop += anchor.offsetTop - top
    lastTop = el.scrollTop
  }
}

const controller = new AbortController()
let timer: ReturnType<typeof setTimeout>
async function read(start?: number): Promise<CalendarData> {
  const query = start === undefined ? '' : '?start=' + iso(start)
  const res = await fetch('/api/v1/market/calendar' + query, { signal: controller.signal })
  if (!res.ok) throw new Error('calendar unavailable')
  return res.json()
}

async function refresh() {
  clearTimeout(timer)
  try {
    const snapshot = await read()
    if (controller.signal.aborted) return
    const first = !data.value
    const center = day(snapshot.fetchedAt)
    data.value = snapshot
    error.value = false
    now.value = Date.now() / 1000
    await merge(center - 7, 15, snapshot.events, true)
    if (first) {
      const target = props.initialTimes?.map(day).find(d => days.has(d) && d >= today.value)
      jumpTo(target ?? today.value)
    }
  } catch {
    error.value = true
  } finally {
    now.value = Date.now() / 1000
    if (!controller.signal.aborted) timer = setTimeout(refresh, data.value ? 30_000 : 5_000)
  }
}

async function load(edge: Edge) {
  if (pages[edge] === 'loading' || !groups.value.length) return
  const start = edge === 'before' ? groups.value[0].date - 7 : groups.value[groups.value.length - 1].date + 1
  pages[edge] = 'loading'
  try {
    const page = await read(start)
    if (controller.signal.aborted) return
    await merge(start, 7, page.events, false)
    pages[edge] = 'idle'
  } catch {
    pages[edge] = 'failed'
  }
}

function onScroll() {
  const el = list.value!
  const y = el.scrollTop
  if (y < lastTop && y < 80 && pages.before === 'idle') void load('before')
  if (y > lastTop && el.scrollHeight - el.clientHeight - y < 80 && pages.after === 'idle') void load('after')
  lastTop = y
}

onMounted(() => {
  dialog.value?.showModal()
  void refresh()
})
onUnmounted(() => {
  controller.abort()
  clearTimeout(timer)
})
</script>

<template>
  <Teleport to="body">
    <dialog ref="dialog" aria-label="财经日历" @cancel.prevent="emit('close')" @click.self="emit('close')">
      <div class="paper">
        <header>
          <div class="headline">
            <CalendarDays :size="19" /><h2>财经日历</h2>
            <small>北京时间</small>
            <button type="button" class="today" :disabled="!visibleGroups.length" @click="jumpTo(today)">回到今天</button>
            <button type="button" class="close" aria-label="关闭财经日历" @click="emit('close')"><X :size="19" /></button>
          </div>
          <p v-if="error && data" class="warning" role="status">更新延迟，当前显示上次获取的数据</p>
          <p v-else-if="data?.stale || data?.weekStale" class="warning" role="status">
            {{ !data.weekFetchedAt ? '仅今日可用，其他日期正在重试…' : data.stale && data.weekStale ? '日历更新延迟' : data.stale ? '今日数据更新延迟' : '前后两周更新延迟，今日数据正常' }}
          </p>
        </header>
        <p v-if="!data" class="empty" role="status">{{ error ? '财经日历暂不可用，正在重试…' : '正在读取财经日历…' }}</p>
        <div v-else ref="list" class="timeline" role="region" aria-label="财经日历时间轴" tabindex="0" @scroll="onScroll">
          <button type="button" class="more" :disabled="pages.before === 'loading'" @click="load('before')">
            <ChevronUp :size="15" />{{ pages.before === 'failed' ? '加载失败，重试前 7 天' : pages.before === 'loading' ? '正在加载…' : '加载前 7 天' }}
          </button>
          <p v-if="!visibleGroups.length && !data.weekStale && !data.stale && !error" class="empty" role="status">这段时间暂无重点经济数据</p>
          <section v-for="group in visibleGroups" :key="group.date" :data-day="group.date"
            :class="{ current: group.date === today }">
            <h3 :aria-current="group.date === today ? 'date' : undefined">
              <time :datetime="iso(group.date)">{{ group.label }}</time>
              <span v-if="group.date === today" class="tag">今天</span>
              <small>{{ group.rows.length }} 项</small>
            </h3>
            <article v-for="event in group.rows" :key="event.time + event.title">
              <div class="when">
                <time>{{ clock(event.time) }}</time>
                <span class="stars" :aria-label="'重要性 ' + event.importance + ' 星'">{{ '★'.repeat(event.importance) }}{{ '☆'.repeat(3 - event.importance) }}</span>
              </div>
              <div>
                <div class="subject">
                  <strong>{{ event.title }}</strong>
                  <small :class="{ done: status(event) === '已公布' }">{{ status(event) }}</small>
                </div>
                <table>
                  <thead><tr><th>指标</th><th>前值</th><th>预期</th><th>公布</th></tr></thead>
                  <tbody>
                    <tr v-for="item in event.indicators" :key="item.name">
                      <th scope="row">{{ item.name }}</th>
                      <td>{{ item.previous || '—' }}</td><td>{{ item.forecast || '—' }}</td><td>{{ item.actual || '—' }}</td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </article>
          </section>
          <button type="button" class="more" :disabled="pages.after === 'loading'" @click="load('after')">
            <ChevronDown :size="15" />{{ pages.after === 'failed' ? '加载失败，重试后 7 天' : pages.after === 'loading' ? '正在加载…' : '加载后 7 天' }}
          </button>
        </div>
        <footer>
          <span>百度财经</span>
          <span v-if="data">{{ stamp(data.fetchedAt) }} 更新</span>
        </footer>
      </div>
    </dialog>
  </Teleport>
</template>

<style scoped>
:global(body:has(dialog[aria-label="财经日历"][open])) { overflow: hidden; }
dialog {
  width: min(540px, 100%); height: 100dvh; max-width: 100%; max-height: 100dvh;
  margin: 0 0 0 auto; padding: 0; border: none; background: var(--panel); color: var(--text);
  font-size: 14px; font-variant-numeric: tabular-nums; overflow: hidden;
}
dialog::backdrop { background: var(--modal-backdrop); }
.paper { display: flex; flex-direction: column; height: 100%; }
header { border-bottom: 1px solid var(--line); }
.headline, h3, .more, .subject, footer { display: flex; align-items: center; gap: 10px; }
.headline { padding: 10px 12px 10px 20px; }
.headline > svg, .stars, .today, .warning, .current h3 time { color: var(--coin); }
h2, h3, p { margin: 0; }
h2 { font-size: 16px; }
button { color: inherit; font: inherit; background: none; border: 0; cursor: pointer; padding: 0; }
.close { display: grid; place-items: center; width: 36px; height: 36px; }
.today { margin-left: auto; padding: 6px 10px; border: 1px solid var(--line); border-radius: 6px; font-size: 12px; color: var(--coin); }
.more { width: 100%; height: 44px; justify-content: center; color: var(--muted); font-size: 12px; gap: 5px; }
button:hover { color: var(--coin); background: var(--card-soft); }
.warning { font-size: 12px; padding: 9px 20px; background: var(--card-soft); }
.timeline {
  position: relative; flex: 1; min-height: 0; overflow-y: auto; overscroll-behavior: contain;
  overflow-anchor: none; outline-offset: -2px; scrollbar-width: thin;
}
section { margin: 0 20px 0 23px; border-left: 1px solid var(--line); }
h3 { position: relative; padding: 0 0 0 18px; height: 42px; font-size: 14px; }
h3::before {
  content: ''; position: absolute; left: -5px; width: 9px; height: 9px; background: var(--muted);
  box-shadow: 0 0 0 4px var(--panel); border-radius: 50%;
}
h3::after { content: ''; flex: 1; height: 1px; background: var(--line); }
.current h3 { height: 50px; }
.current h3::before { background: var(--coin); box-shadow: 0 0 0 4px color-mix(in srgb, var(--coin) 16%, var(--panel)); }
.current h3::after { background: color-mix(in srgb, var(--coin) 34%, var(--panel)); }
.tag { color: var(--coin); border-radius: 4px; font-size: 12px; padding: 2px 6px; background: color-mix(in srgb, var(--coin) 12%, var(--panel)); }
footer, small, thead { font-size: 12px; color: var(--muted); font-weight: 400; }
article { display: grid; grid-template-columns: 56px minmax(0, 1fr); gap: 14px; margin-left: 18px; padding: 11px 0 15px; }
article + article { border-top: 1px solid var(--line); padding-top: 15px; }
.when { display: flex; flex-direction: column; gap: 5px; }
.when time { font-size: 16px; font-weight: 600; }
.stars { font-size: 12px; letter-spacing: 1px; }
.subject, footer { justify-content: space-between; }
.subject small { white-space: nowrap; padding: 3px 7px; border-radius: 5px; background: var(--card); }
.subject .done { color: var(--ok); background: color-mix(in srgb, var(--ok) 10%, var(--panel)); }
table { width: 100%; table-layout: fixed; border-collapse: collapse; margin-top: 8px; font-size: 13px; }
th, td { padding: 4px 0; font-weight: 400; overflow-wrap: anywhere; text-align: right; }
th:first-child { width: 38%; text-align: left; }
td:last-child { font-weight: 600; }
.empty { margin: 64px 18px; text-align: center; color: var(--muted); }
footer { margin-top: auto; padding: 12px 20px max(12px, env(safe-area-inset-bottom)); border-top: 1px solid var(--line); }
@media (max-width: 440px) {
  .headline { padding: 8px 8px 8px 14px; gap: 7px; }
  section { margin: 0 14px 0 16px; }
  h3 { padding-left: 14px; gap: 7px; }
  article { grid-template-columns: 1fr; gap: 8px; margin-left: 14px; }
  .when { flex-direction: row; gap: 10px; align-items: center; }
  th:first-child { width: 34%; }
}
</style>
