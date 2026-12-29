<script setup lang="ts">
import { computed, nextTick, onMounted, ref, shallowRef, watch } from 'vue'
import { fetchExpressNews } from '@/features/market/api/expressNews'
import { useInfiniteScroll } from '@/features/market/composables/useInfiniteScroll'
import { useTrendClass } from '@/features/market/composables/useTrendClass'
import { formatPct } from '@/utils/format'
import type { ExpressNewsItem, ExpressNewsTag } from '@/features/market/types/expressNews'
import { EXPRESS_NEWS_TABS } from '@/features/market/types/expressNews'

const PAGE_SIZE = 20

const { priceClass } = useTrendClass()

const activeTag = ref<ExpressNewsTag>('')
const page = ref(0)
const hasMore = ref(true)
const loading = ref(false)
const loadingMore = ref(false)
const error = ref('')
const fetchedAt = ref(0)

const sentinel = ref<HTMLElement | null>(null)

interface ViewEntity {
  code: string
  name: string
  logoUrl?: string
  changePct?: number
  tagLabel: string
  trendClass: string
}

interface ViewNewsItem {
  id: string
  provider: string
  timeLabel: string
  contentText: string
  important: boolean
  thirdUrl?: string
  relatedLogos: ViewEntity[]
  entities: ViewEntity[]
}

type DisplayRow =
  | { type: 'date'; key: string; label: string }
  | { type: 'item'; key: string; item: ViewNewsItem }

const displayRows = shallowRef<DisplayRow[]>([])

const updatedLabel = computed(() => {
  if (!fetchedAt.value) return ''
  return new Date(fetchedAt.value * 1000).toLocaleTimeString('zh-CN', { hour12: false })
})

function dateKey(ts: number): string {
  const d = new Date(ts * 1000)
  return `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`
}

function formatDateHeader(ts: number): string {
  const d = new Date(ts * 1000)
  const weekdays = ['星期日', '星期一', '星期二', '星期三', '星期四', '星期五', '星期六']
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}年${pad(d.getMonth() + 1)}月${pad(d.getDate())}日 ${weekdays[d.getDay()]}`
}

function formatNewsTime(ts: number): string {
  const d = new Date(ts * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function marketPrefix(market: string): string {
  const m = market.toLowerCase()
  if (m === 'hk') return 'HK'
  if (m === 'us') return 'US'
  if (m === 'ab' || m === 'cn' || m === 'sh' || m === 'sz') return 'A'
  return market.toUpperCase()
}

function newsContent(item: ExpressNewsItem): string {
  const title = item.title.trim()
  const body = item.body.trim()
  if (!title) return body
  if (body.startsWith(`【${title}】`) || body.startsWith(title)) return body
  return `【${title}】${body}`
}

function toViewEntity(entity: NonNullable<ExpressNewsItem['entities']>[number]): ViewEntity {
  const prefix = marketPrefix(entity.market)
  const name = entity.name.length > 12 ? `${entity.name.slice(0, 10)}…` : entity.name
  const changePct = entity.changePct ?? 0
  return {
    code: entity.code,
    name: entity.name,
    logoUrl: entity.logoUrl,
    changePct,
    tagLabel: `${prefix} ${name} ${formatPct(changePct)}`,
    trendClass: priceClass(changePct),
  }
}

function toViewItem(item: ExpressNewsItem): ViewNewsItem {
  const entities = (item.entities ?? []).map(toViewEntity)
  return {
    id: item.id,
    provider: item.provider || '--',
    timeLabel: formatNewsTime(item.publishTime),
    contentText: newsContent(item),
    important: Boolean(item.important),
    thirdUrl: item.thirdUrl,
    relatedLogos: entities.slice(0, 3).filter((e) => !!e.logoUrl),
    entities,
  }
}

function buildRows(items: ExpressNewsItem[]): DisplayRow[] {
  const rows: DisplayRow[] = []
  let lastDate = ''
  for (const raw of items) {
    const key = dateKey(raw.publishTime)
    if (key !== lastDate) {
      rows.push({ type: 'date', key: `date-${key}`, label: formatDateHeader(raw.publishTime) })
      lastDate = key
    }
    rows.push({ type: 'item', key: raw.id, item: toViewItem(raw) })
  }
  return rows
}

function appendRows(rows: DisplayRow[], fresh: ExpressNewsItem[], prevLastDateKey: string): string {
  let lastDate = prevLastDateKey
  for (const raw of fresh) {
    const key = dateKey(raw.publishTime)
    if (key !== lastDate) {
      rows.push({ type: 'date', key: `date-${key}`, label: formatDateHeader(raw.publishTime) })
      lastDate = key
    }
    rows.push({ type: 'item', key: raw.id, item: toViewItem(raw) })
  }
  return lastDate
}

let lastDateKey = ''

const seenIds = new Set<string>()

async function loadPage(pageNum: number, append: boolean) {
  if (pageNum === 0) {
    loading.value = true
    error.value = ''
  } else {
    loadingMore.value = true
  }

  try {
    const resp = await fetchExpressNews({
      tag: activeTag.value,
      pn: pageNum,
      rn: PAGE_SIZE,
    })
    fetchedAt.value = resp.fetchedAt
    hasMore.value = resp.hasMore
    page.value = pageNum

    if (append) {
      const fresh = resp.items.filter((item) => !seenIds.has(item.id))
      for (const item of fresh) seenIds.add(item.id)
      const nextRows = displayRows.value.slice()
      lastDateKey = appendRows(nextRows, fresh, lastDateKey)
      displayRows.value = nextRows

      // Overlap at page boundaries should be rare; skip empty pages instead of stalling.
      if (fresh.length === 0 && resp.hasMore) {
        return loadPage(pageNum + 1, true)
      }
    } else {
      seenIds.clear()
      for (const item of resp.items) seenIds.add(item.id)
      displayRows.value = buildRows(resp.items)
      const tail = resp.items[resp.items.length - 1]
      lastDateKey = tail ? dateKey(tail.publishTime) : ''
    }
  } catch (e) {
    const msg = e instanceof Error ? e.message : '快讯加载失败'
    if (!append) {
      error.value = msg
      displayRows.value = []
      seenIds.clear()
      lastDateKey = ''
    }
  } finally {
    loading.value = false
    loadingMore.value = false
    reconnect()
  }
}

function resetAndLoad() {
  page.value = 0
  hasMore.value = true
  void loadPage(0, false)
}

async function loadMore() {
  if (loading.value || loadingMore.value || !hasMore.value) return
  await loadPage(page.value + 1, true)
  await nextTick()
  reconnect()
}

function canLoadMore() {
  return !loading.value && !loadingMore.value && hasMore.value && displayRows.value.length > 0
}

const { reconnect } = useInfiniteScroll(sentinel, loadMore, canLoadMore, {
  rootMargin: 320,
})

watch(activeTag, () => resetAndLoad())

onMounted(() => {
  void loadPage(0, false)
})
</script>

<template>
  <section class="express-news">
    <header class="en-head">
      <div class="en-title">
        <h2>7*24快讯</h2>
        <p v-if="updatedLabel" class="en-meta">更新于 {{ updatedLabel }}</p>
      </div>
      <div class="en-tabs" role="tablist" aria-label="快讯分类">
          <button
            v-for="tab in EXPRESS_NEWS_TABS"
            :key="tab.label"
            type="button"
            class="en-tab"
            :class="{ active: activeTag === tab.value }"
            :disabled="loading"
            @click="activeTag = tab.value"
          >
            {{ tab.label }}
          </button>
      </div>
    </header>

    <div class="en-table-head" aria-hidden="true">
      <span>时间</span>
      <span>关联</span>
      <span>内容</span>
      <span>来源</span>
    </div>

    <p v-if="loading && !displayRows.length" class="en-status">快讯加载中…</p>
    <p v-else-if="error && !displayRows.length" class="en-status en-error">{{ error }}</p>
    <p v-else-if="!displayRows.length" class="en-status">暂无快讯</p>

    <div v-else class="en-list">
      <template v-for="row in displayRows" :key="row.key">
        <div v-if="row.type === 'date'" class="en-date-row">{{ row.label }}</div>
        <article v-else class="en-row" :class="{ important: row.item.important }">
          <time class="en-col-time">{{ row.item.timeLabel }}</time>
          <div class="en-col-related">
            <img
              v-for="entity in row.item.relatedLogos"
              :key="`${row.item.id}-${entity.code}`"
              class="en-logo"
              :src="entity.logoUrl"
              :alt="entity.name"
              width="22"
              height="22"
              decoding="async"
              loading="lazy"
            />
          </div>
          <div class="en-col-content">
            <p class="en-text">
              <span v-if="row.item.important" class="en-important" aria-label="重要">重要</span>
              <a
                v-if="row.item.thirdUrl"
                class="en-link"
                :href="row.item.thirdUrl"
                target="_blank"
                rel="noopener noreferrer"
              >{{ row.item.contentText }}</a>
              <template v-else>{{ row.item.contentText }}</template>
            </p>
            <div v-if="row.item.entities.length" class="en-entity-tags">
              <span
                v-for="entity in row.item.entities"
                :key="`${row.item.id}-tag-${entity.code}`"
                class="en-entity-tag"
                :class="entity.trendClass"
              >
                {{ entity.tagLabel }}
              </span>
            </div>
          </div>
          <span class="en-col-source">{{ row.item.provider }}</span>
        </article>
      </template>
    </div>

    <div class="en-footer">
      <div ref="sentinel" class="en-sentinel" aria-hidden="true" />
      <p v-if="loadingMore" class="en-status">加载更多…</p>
      <p v-else-if="!hasMore && displayRows.length" class="en-status en-end">已加载全部</p>
    </div>
  </section>
</template>

<style scoped>
.express-news {
  width: 100%;
  margin-top: 16px;
  padding: 10px 12px;
  background: var(--card);
  border-radius: 6px;
  text-align: left;
  contain: layout style;
}

.en-head {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-bottom: 10px;
}

.en-title h2 {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  color: var(--text-strong);
}

.en-meta {
  margin: 4px 0 0;
  font-size: 11px;
  color: var(--muted);
}

.en-tabs {
  display: flex;
  gap: 4px;
  flex: 1 1 auto;
  min-width: 0;
  overflow-x: auto;
  -webkit-overflow-scrolling: touch;
  scrollbar-width: none;
}

.en-tabs::-webkit-scrollbar {
  display: none;
}

.en-tab {
  border: 0;
  border-bottom: 2px solid transparent;
  background: transparent;
  color: var(--text);
  padding: 6px 10px;
  font-size: 13px;
  cursor: pointer;
  flex: 1 1 0;
  min-width: 44px;
  white-space: nowrap;
}

.en-tab.active {
  color: var(--coin);
  border-bottom-color: var(--coin);
  font-weight: 600;
}

.en-tab:disabled {
  opacity: 0.6;
  cursor: default;
}

.en-table-head,
.en-row {
  display: grid;
  grid-template-columns: 72px 56px minmax(0, 1fr) 64px;
  gap: 8px;
  align-items: start;
}

@media (min-width: 641px) {
  /* No related logos: drop the middle column so content keeps full width */
  .express-news:not(:has(.en-logo)) .en-table-head,
  .en-row:not(:has(.en-logo)) {
    grid-template-columns: 72px minmax(0, 1fr) 64px;
  }

  .express-news:not(:has(.en-logo)) .en-table-head span:nth-child(2) {
    display: none;
  }
}

.en-table-head {
  padding: 8px 10px;
  background: var(--card-soft);
  border-radius: 6px;
  font-size: 12px;
  color: var(--muted);
  margin-bottom: 4px;
}

.en-list {
  contain: layout style;
}

.en-date-row {
  padding: 10px 10px 6px;
  font-size: 13px;
  font-weight: 600;
  color: var(--text-strong);
  border-top: 1px solid var(--line);
}

.en-list > .en-date-row:first-child {
  border-top: 0;
  padding-top: 4px;
}

.en-row {
  padding: 8px 10px;
  border-bottom: 1px solid rgba(148, 163, 184, 0.12);
}

.en-important {
  display: inline-block;
  margin-right: 6px;
  padding: 1px 5px;
  border-radius: 3px;
  font-size: 10px;
  font-weight: 700;
  line-height: 1.4;
  color: #fff;
  background: var(--warning, #d97706);
  vertical-align: 1px;
}

.en-link {
  color: inherit;
  text-decoration: none;
}

.en-link:hover {
  color: var(--coin);
}

.en-col-time {
  font-size: 12px;
  color: var(--muted);
  white-space: nowrap;
}

.en-col-related {
  display: flex;
  flex-direction: column;
  gap: 4px;
  align-items: center;
  min-height: 0;
}

.en-col-related:empty {
  display: none;
}

.en-logo {
  width: 22px;
  height: 22px;
  border-radius: 50%;
  object-fit: contain;
  background: var(--card-soft);
  flex-shrink: 0;
}

.en-col-content {
  min-width: 0;
}

.en-text {
  margin: 0;
  font-size: 13px;
  line-height: 1.55;
  color: var(--text);
  word-break: break-word;
}

.en-entity-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 6px;
}

.en-entity-tag {
  font-size: 11px;
  padding: 2px 6px;
  border-radius: 4px;
  background: var(--card-soft);
  border: 1px solid var(--line);
  white-space: nowrap;
}

.en-entity-tag.up {
  color: var(--up);
  border-color: color-mix(in srgb, var(--up) 25%, transparent);
  background: color-mix(in srgb, var(--up) 6%, transparent);
}

.en-entity-tag.down {
  color: var(--down);
  border-color: color-mix(in srgb, var(--down) 25%, transparent);
  background: color-mix(in srgb, var(--down) 6%, transparent);
}

.en-entity-tag.flat {
  color: var(--muted);
}

.en-col-source {
  font-size: 12px;
  color: var(--muted);
  text-align: right;
  word-break: break-all;
}

.en-footer {
  min-height: 40px;
}

.en-status {
  text-align: center;
  font-size: 12px;
  color: var(--muted);
  padding: 12px 0;
  margin: 0;
}

.en-error {
  color: var(--danger);
}

.en-end {
  padding-bottom: 4px;
}

.en-sentinel {
  height: 1px;
  width: 100%;
  pointer-events: none;
  margin-top: 8px;
}

@media (max-width: 640px) {
  .en-table-head {
    display: none;
  }

  /* Must beat desktop `.en-row:not(:has(.en-logo))` specificity */
  .en-row,
  .en-row:not(:has(.en-logo)),
  .en-row:has(.en-logo) {
    grid-template-columns: auto minmax(0, 1fr);
    grid-template-areas:
      'time source'
      'content content';
    gap: 2px 8px;
    padding: 8px 4px;
  }

  .en-row:has(.en-logo) {
    grid-template-areas:
      'time source'
      'related related'
      'content content';
    gap: 4px 8px;
  }

  .en-col-time {
    grid-area: time;
  }

  .en-col-source {
    grid-area: source;
  }

  .en-col-related {
    grid-area: related;
    flex-direction: row;
    justify-content: flex-start;
  }

  .en-col-related:empty {
    display: none;
  }

  .en-col-content {
    grid-area: content;
  }

  .en-text {
    line-height: 1.5;
  }
}
</style>
