<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useDisplayStore } from '@/stores/display'
import { ArrowUpRight, Eye, EyeOff, Moon, Sparkles, Sunrise, X } from '@lucide/vue'
import { useAuthStore } from '@/features/auth/stores/auth'
import { useChartStore } from '@/features/market/stores/chart'
import { useMarketStore } from '@/features/market/stores/market'
import { briefing, type Issue, type Quote, type Report, type Subscription } from './api'

const props = defineProps<{ preview?: Subscription }>()
const emit = defineEmits<{ close: []; read: []; calendar: [times: number[]] }>()
const auth = useAuthStore()
const chart = useChartStore()
const market = useMarketStore()
const dialog = ref<HTMLDialogElement>()
const issues = ref<Issue[]>([])
const report = ref<Report>()
const loading = ref(true)
const error = ref('')
const more = ref(false)
const revealed = ref(false)
const display = useDisplayStore()
watch(() => display.hideAssets, () => { revealed.value = false })
const morning = computed(() => report.value?.edition === 'morning')
const crypto = computed(() => report.value?.quotes.filter(q => !q.session) ?? [])
const indices = computed(() => report.value?.quotes.filter(q => q.session) ?? [])
const personal = computed(() => report.value?.personal)
const previewEdition = computed(() => {
  const sub = props.preview
  if (!sub || sub.morning === sub.evening) return undefined
  return sub.morning ? 'morning' : 'evening'
})
const money = new Intl.NumberFormat('zh-CN', { style: 'currency', currency: 'CNY' })
let active = true

function date(ts: number) {
  return new Date((ts + 8 * 3600) * 1000).toISOString().slice(0, 16).replace('T', ' ')
}
function label(item: Issue) {
  return date(item.cutoff).slice(0, 10) + (item.edition === 'morning' ? ' 早报' : ' 晚报')
}
function pct(n: number) {
  return (n > 0 ? '+' : '') + n.toFixed(2) + '%'
}
function color(n: number) {
  return n > 0 ? 'up' : n < 0 ? 'down' : ''
}

async function load(id?: number) {
  loading.value = true
  error.value = ''
  revealed.value = false
  report.value = undefined
  const token = auth.token
  try {
    if (!id) {
      const page = await briefing.issues(token, issues.value.at(-1)?.cutoff, previewEdition.value)
      issues.value.push(...page)
      more.value = page.length === 30
      id = page[0]?.id ?? issues.value.at(-1)?.id
    }
    if (!id || !active) return
    const data = await briefing.get(props.preview ? '' : token, id)
    if (!active || token !== auth.token) return
    if (props.preview?.includeHoldings) data.personal = await briefing.preview(token) ?? undefined
    if (!active || token !== auth.token) return
    report.value = data
    const item = issues.value.find(i => i.id === id)
    if (!props.preview && item?.unread && token) {
      void briefing.read(token, id).then(() => {
        if (token === auth.token && item.unread) {
          item.unread = false
          emit('read')
        }
      }).catch(() => {})
    }
  } catch (e) {
    error.value = e instanceof Error ? e.message : '加载失败'
  } finally {
    loading.value = false
    if (dialog.value) dialog.value.scrollTop = 0
  }
}

function openQuote(q: Quote) {
  emit('close')
  if (!q.session) return chart.open(q.id)
  chart.openIndex(market.indices.find(i => i.id === q.id) ?? {
    id: q.id, name: q.name, price: q.price, changePct: q.change, stale: true, updatedAt: q.session,
  })
}

function openMoment(symbol: string, id: string, time: number) {
  emit('close')
  chart.candles = []
  chart.interval = Date.now() / 1000 - time < 290 * 3600 ? '1h' : '1d'
  chart.open(symbol)
  chart.focusEvent = id
}

function ask() {
  const r = report.value
  if (!r) return
  const facts = r.quotes.map(q => q.name + (q.session ? q.session + ' 收盘' : ' 12 小时') + pct(q.change))
  chart.reviewRequest = {
    prompt: '结合截至北京时间 ' + date(r.cutoff) + ' 的观澜日报行情（' + facts.join('，') + '），分析值得关注的变化和风险，区分当时与最新数据。',
    event: false, briefing: true,
  }
  emit('close')
}

onMounted(() => {
  dialog.value?.showModal()
  void load()
})
onUnmounted(() => { active = false })
</script>

<template>
  <Teleport to="body">
    <dialog ref="dialog" aria-label="观澜日报" @cancel.prevent="emit('close')" @click.self="emit('close')">
      <div class="paper">
        <header>
          <strong>{{ preview ? '订阅预览' : '观澜日报' }}</strong>
          <select v-if="!preview && issues.length" aria-label="往期日报" :disabled="loading" :value="report?.id"
            @change="load(Number(($event.target as HTMLSelectElement).value))">
            <option v-for="item in issues" :key="item.id" :value="item.id">{{ label(item) }}{{ item.unread ? ' · 未读' : '' }}</option>
            <option v-if="more" value="0">更早的日报…</option>
          </select>
          <button aria-label="关闭日报" @click="emit('close')"><X :size="19" /></button>
        </header>

        <article v-if="report" :key="report.id">
          <div class="masthead">
            <div class="eyebrow"><component :is="morning ? Sunrise : Moon" :size="18" /> MARKETPULSE</div>
            <h1>{{ morning ? '观澜早报' : '观澜晚报' }}</h1>
            <div class="stamp">{{ date(report.cutoff).slice(0, 10) }} · 北京时间 {{ date(report.cutoff).slice(11) }} 截止</div>
          </div>
          <div v-if="report.summary" class="summary">
            <b><Sparkles :size="14" /> AI 摘要</b>
            <p>{{ report.summary }}</p>
          </div>
          <p v-else class="note">数据版 · 本期未生成 AI 摘要</p>

          <section v-if="crypto.length || indices.length">
            <h2>{{ morning ? '隔夜市场' : '日间市场' }}</h2>
            <template v-for="(group, i) in [crypto, indices]" :key="i">
              <template v-if="group.length">
                <p class="note">{{ i ? group[0].session + ' · 较前收盘' : (morning ? '昨日 20:00 至今日 08:00' : '今日 08:00 至 20:00') + ' · USDT' }}</p>
                <div class="tiles" :class="{ pair: group.length === 2 }">
                  <button v-for="q in group" :key="q.id" class="quote" :disabled="!!preview" @click="openQuote(q)">
                    <span>{{ q.name }} <ArrowUpRight v-if="!preview" :size="13" /></span>
                    <strong :class="color(q.change)">{{ pct(q.change) }}</strong>
                    <small>{{ q.price.toLocaleString('zh-CN', { maximumFractionDigits: 2 }) }}</small>
                  </button>
                </div>
              </template>
            </template>
            <div v-if="report.breadth" class="breadth">
              <span>A 股 <b class="up">{{ report.breadth.up }} 家上涨</b> · <b class="down">{{ report.breadth.down }} 家下跌</b></span>
              <span v-if="report.breadth.sector">热门板块 · {{ report.breadth.sector }} {{ pct(report.breadth.sectorChange) }}</span>
              <span v-if="report.breadth.flow">主力净流入 · {{ report.breadth.flowName }} {{ report.breadth.flow }}</span>
            </div>
          </section>

          <section v-if="personal" class="assets">
            <h2>我的资产
              <small v-if="display.hideAssets">已隐藏资产金额</small>
              <button v-else :aria-label="revealed ? '隐藏金额' : '显示金额'" @click="revealed = !revealed">
                <component :is="revealed ? Eye : EyeOff" :size="16" />
              </button>
            </h2>
            <strong>{{ revealed ? money.format(personal.total) : '¥ ••••••' }}</strong>
            <p v-if="personal.delta != null">较昨日快照
              <b :class="color(personal.delta)">{{ personal.percent == null ? '' : pct(personal.percent) }}
                {{ revealed ? money.format(personal.delta) : '••••' }}</b>
            </p>
            <p v-else>暂无昨日快照，暂不计算变化</p>
            <p v-if="personal.movers.length">持仓表现
              <span v-for="m in personal.movers" :key="m.symbol" :class="color(m.change)">
                {{ m.symbol }} {{ m.period === '24h' ? '24 小时' : m.period === 'day' ? '日内' : '' }} {{ pct(m.change) }}
              </span>
            </p>
            <small>{{ date(personal.asOf) }} 估值 · 变化可能包含持仓调整，不代表投资收益。</small>
          </section>
          <p v-else-if="preview?.includeHoldings" class="note">暂无持仓或行情不完整，暂不展示资产估值。</p>
          <p v-if="preview?.pushPlus && preview.includeHoldings" class="note">
            {{ preview.pushAmounts ? '微信将包含资产金额。' : '微信不发送资产金额。' }}
          </p>

          <section v-if="report.events.length">
            <h2>重点异动</h2>
            <details v-for="item in report.events" :key="item.id">
              <summary><time>{{ date(item.time).slice(11) }}</time> {{ item.title }}</summary>
              <p>{{ item.description }}</p>
              <button v-if="!preview && item.symbol && item.symbol !== 'MARKET'" class="link"
                @click="openMoment(item.symbol, item.id, item.time)">查看 {{ item.symbol }} K 线 <ArrowUpRight :size="14" /></button>
            </details>
          </section>

          <section v-if="report.calendar?.length">
            <h2>{{ morning ? '今日关注' : '今晚关注' }}</h2>
            <p v-for="item in report.calendar" :key="item.time + item.title">
              <time>{{ date(item.time).slice(0, 10) !== date(report.cutoff).slice(0, 10) ? '次日 ' : '' }}{{ date(item.time).slice(11) }}</time>
              {{ item.title }}
            </p>
            <button v-if="!preview && (market.ingestHealth?.ingest?.calendar ?? 'disabled') !== 'disabled'"
              type="button" class="link" @click="emit('calendar', report.calendar.map(item => item.time))">查看财经日历 <ArrowUpRight :size="14" /></button>
          </section>

          <section v-if="report.news.length">
            <h2>精选快讯</h2>
            <div v-for="n in report.news" :key="n.title" class="news">
              <time>{{ date(n.time).slice(11) }}</time>
              <div>
                <a v-if="n.url" :href="n.url" target="_blank" rel="noopener noreferrer">{{ n.title }} <ArrowUpRight :size="13" /></a>
                <span v-else>{{ n.title }}</span>
                <small>{{ n.provider }}</small>
              </div>
            </div>
          </section>
        </article>
        <p v-else-if="error" class="empty">{{ error }} <button class="link" @click="load(issues[0]?.id)">重试</button></p>
        <p v-else-if="!loading && previewEdition" class="empty">暂无已发布的{{ previewEdition === 'morning' ? '早报' : '晚报' }}。</p>
        <p v-else class="empty">{{ loading ? '正在读取日报…' : '暂无已发布的日报。每天北京时间 08:00、20:00 更新。' }}</p>
        <footer v-if="!preview">
          <RouterLink :to="auth.token ? '/user/briefing' : { name: 'login', query: { redirect: '/user/briefing' } }">
            {{ auth.token ? '管理订阅' : '登录订阅' }}
          </RouterLink>
          <button v-if="auth.token && report?.quotes.length && market.ingestHealth?.ai === 'enabled'" class="link" @click="ask">
            <Sparkles :size="15" /> 继续问观澜
          </button>
        </footer>
      </div>
    </dialog>
  </Teleport>
</template>

<style scoped>
:global(body:has(dialog[aria-label="观澜日报"][open])) { overflow: hidden; }
dialog {
  width: min(560px, 100%); height: 100dvh; max-width: 100%; max-height: 100dvh;
  margin: 0 0 0 auto; padding: 0; border: 0; color: var(--text); background: var(--panel);
  overscroll-behavior: contain; font-size: 14px; line-height: 1.65; font-variant-numeric: tabular-nums;
}
dialog::backdrop { background: var(--modal-backdrop); }
.paper { display: flex; flex-direction: column; min-height: 100%; }
header, footer { display: flex; align-items: center; gap: 12px; padding: 13px 22px; background: var(--panel); }
header { position: sticky; top: 0; border-bottom: 1px solid var(--line); z-index: 1; }
header strong { margin-right: auto; }
footer { justify-content: space-between; border-top: 1px solid var(--line); margin-top: auto; padding-bottom: max(16px, env(safe-area-inset-bottom)); }
select { background: var(--card); color: var(--text); border: 1px solid var(--line); border-radius: 6px; padding: 6px; font-size: 12px; }
button, a { color: inherit; cursor: pointer; text-decoration: none; }
button { background: none; padding: 0; border: 0; font: inherit; display: inline-flex; gap: 6px; align-items: center; }
button:disabled { cursor: default; }
footer a, .link, a:hover, button:not(:disabled):hover { color: var(--coin); }
article { padding: 22px 26px 30px; overflow-wrap: anywhere; }
.masthead { border-bottom: 2px solid var(--coin); padding-bottom: 16px; }
.eyebrow, .summary b, h2 { display: flex; align-items: center; gap: 8px; }
.eyebrow { color: var(--coin); letter-spacing: 2px; font-size: 11px; font-weight: 600; }
h1 { font-family: 'Songti SC', 'SimSun', serif; font-size: 32px; letter-spacing: 3px; margin: 6px 0; line-height: 1.35; }
.stamp, small, .note, time { font-size: 12px; color: var(--muted); }
section { margin-top: 24px; }
h2 { font-size: 16px; line-height: 1.5; margin: 0 0 8px; }
p { margin: 7px 0; }
.summary { margin-top: 16px; }
.summary b { color: var(--coin); font-size: 13px; }
.summary p { line-height: 1.85; }
.tiles { display: grid; grid-template-columns: repeat(3, 1fr); gap: 8px; margin: 8px 0 14px; }
.tiles.pair { grid-template-columns: repeat(2, 1fr); }
.quote, .assets { border: 1px solid var(--line); background: var(--card-soft); border-radius: 8px; padding: 12px; }
.quote { flex-direction: column; gap: 2px; align-items: flex-start; font-size: 13px; }
.quote:not(:disabled):hover { border-color: var(--coin); }
.quote span { display: flex; align-items: center; justify-content: space-between; width: 100%; }
.quote svg { color: var(--muted); }
.quote strong, .assets strong { font-size: 19px; }
.up { color: var(--up); }
.down { color: var(--down); }
.assets { font-size: 13px; }
.assets span { display: inline-block; margin-left: 6px; }
.breadth { display: grid; gap: 3px; font-size: 13px; }
details, .news { padding: 10px 0; border-bottom: 1px solid var(--line); }
summary { cursor: pointer; }
time { margin-right: 6px; }
.news { display: grid; grid-template-columns: 50px 1fr; }
.news small { display: block; margin-top: 3px; }
.news:last-child { border: none; }
.empty { margin: 42px 22px; color: var(--muted); }
@media (max-width: 480px) {
  article, header, footer { padding-inline: 16px; }
  .quote { padding: 8px; font-size: 12px; }
  .quote strong { font-size: 16px; }
  .tiles { gap: 5px; }
  header { gap: 6px; }
}
</style>
