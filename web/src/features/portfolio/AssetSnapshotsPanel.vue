<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import MpListTable from '@/components/MpListTable.vue'
import type { MpColumn, MpSortOrder } from '@/components/mpListTable'
import { useAuthStore } from '@/features/auth/stores/auth'
import { useDisplayStore } from '@/stores/display'
import * as api from './api'
import type { PortfolioSnapshot } from './types'

const COLUMNS_FULL: MpColumn[] = [
  { key: 'date', label: '日期', sortable: true, width: '16%' },
  { key: 'totalValueCny', label: '总资产', sortable: true, width: '16%', align: 'right' },
  { key: 'dailyProfit', label: '日收益', sortable: true, width: '16%', align: 'right' },
  { key: 'dailyProfitRate', label: '日收益率', sortable: false, width: '14%', align: 'right' },
  { key: 'totalProfit', label: '累计收益', sortable: false, width: '18%', align: 'right' },
  { key: 'totalProfitRate', label: '累计收益率', sortable: false, width: '14%', align: 'right' },
]

const COLUMNS_COMPACT: MpColumn[] = [
  { key: 'date', label: '日期', sortable: true, width: '22%' },
  { key: 'totalValueCny', label: '总资产', sortable: true, width: '26%', align: 'right' },
  { key: 'dailyProfit', label: '日收益', sortable: true, width: '26%', align: 'right' },
  { key: 'totalProfit', label: '累计', sortable: false, width: '26%', align: 'right' },
]

const auth = useAuthStore()
const display = useDisplayStore()
const items = ref<PortfolioSnapshot[]>([])
const page = ref(1)
const pageSize = ref(10)
const total = ref(0)
const loading = ref(false)
const error = ref('')
const sortBy = ref('date')
const sortOrder = ref<MpSortOrder>('desc')
const compact = ref(false)

const columns = computed(() => (compact.value ? COLUMNS_COMPACT : COLUMNS_FULL))

let mq: MediaQueryList | null = null
function onMq() {
  compact.value = Boolean(mq?.matches)
}

function fmtMoney(n: number): string {
  if (!Number.isFinite(n)) return '—'
  return n.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
}

function fmtSigned(n: number): string {
  if (!Number.isFinite(n)) return '—'
  const body = Math.abs(n).toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
  if (n > 0) return `+${body}`
  if (n < 0) return `-${body}`
  return body
}

/** rate is decimal (0.0164 => 1.64%) */
function fmtRate(rate: number): string {
  if (!Number.isFinite(rate)) return '—'
  const pct = rate * 100
  const body = Math.abs(pct).toFixed(2)
  if (pct > 0) return `+${body}%`
  if (pct < 0) return `-${body}%`
  return `${body}%`
}

function trendClass(n: number) {
  if (n > 0) return 'up'
  if (n < 0) return 'down'
  return 'flat'
}

async function load(p = page.value) {
  if (!auth.token) return
  loading.value = true
  error.value = ''
  try {
    const res = await api.listSnapshots(auth.token, {
      page: p,
      pageSize: pageSize.value,
      sort: sortBy.value,
      order: sortOrder.value,
    })
    items.value = res.items ?? []
    total.value = res.total
    page.value = res.page
    pageSize.value = res.pageSize
  } catch (e) {
    error.value = e instanceof Error ? e.message : '加载失败'
  } finally {
    loading.value = false
  }
}

function onSort(key: string, order: MpSortOrder) {
  sortBy.value = key
  sortOrder.value = order
  void load(1)
}

onMounted(() => {
  mq = window.matchMedia('(max-width: 680px)')
  onMq()
  mq.addEventListener('change', onMq)
  void load(1)
})

onUnmounted(() => {
  mq?.removeEventListener('change', onMq)
})

defineExpose({ reload: () => load(page.value) })
</script>

<template>
  <section class="snapshots-panel">
    <h2>详情</h2>
    <p v-if="error" class="err">{{ error }}</p>
    <MpListTable
      :columns="columns"
      :page="page"
      :page-size="pageSize"
      :total="total"
      :loading="loading"
      :has-data="items.length > 0"
      empty-text="暂无日快照"
      :sort-by="sortBy"
      :sort-order="sortOrder"
      @sort="onSort"
      @page-change="load"
      @page-size-change="(n) => { pageSize = n; load(1) }"
    >
      <template #header>
        <span />
        <button type="button" class="ghost-btn" :disabled="loading" @click="load(page)">刷新</button>
      </template>
      <tr v-for="(row, idx) in items" :key="row.date" :class="{ zebra: idx % 2 === 1 }">
        <td>
          {{ row.date }}
          <div v-if="row.valuedAt" class="sub">{{ new Date(row.valuedAt).toLocaleTimeString('zh-CN', { hour12: false }) }}</div>
        </td>
        <td class="num">{{ display.mask(fmtMoney(row.totalValueCny)) }}</td>
        <td class="num" :class="trendClass(row.dailyProfit)">
          <div>{{ row.hasDailyBaseline === false ? '无日基准' : display.mask(fmtSigned(row.dailyProfit)) }}</div>
          <div v-if="compact && row.hasDailyBaseline !== false" class="sub">{{ fmtRate(row.dailyProfitRate) }}</div>
        </td>
        <td v-if="!compact" class="num" :class="trendClass(row.dailyProfit)">{{ row.hasDailyBaseline === false ? '—' : fmtRate(row.dailyProfitRate) }}</td>
        <td class="num" :class="trendClass(row.totalProfit)">
          <div>{{ display.mask(fmtSigned(row.totalProfit)) }}</div>
          <div v-if="compact" class="sub">{{ fmtRate(row.totalProfitRate) }}</div>
        </td>
        <td v-if="!compact" class="num" :class="trendClass(row.totalProfit)">{{ fmtRate(row.totalProfitRate) }}</td>
      </tr>
    </MpListTable>
  </section>
</template>

<style scoped>
.snapshots-panel {
  min-width: 0;
  max-width: 100%;
}

.snapshots-panel h2 {
  margin: 0 0 10px;
  font-size: 15px;
  color: var(--coin);
}

.err {
  color: var(--warning);
  font-size: 13px;
  overflow-wrap: anywhere;
}

.num {
  text-align: right;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.sub {
  margin-top: 2px;
  font-size: 11px;
  opacity: 0.85;
}

.up {
  color: var(--up);
}
.down {
  color: var(--down);
}
.flat {
  color: var(--text);
}

.ghost-btn {
  border: 1px solid var(--line);
  background: transparent;
  color: var(--text);
  border-radius: 6px;
  padding: 6px 12px;
  font-size: 12px;
  cursor: pointer;
}

.ghost-btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

:deep(tr.zebra td) {
  background: transparent;
}

:deep(.mp-list) {
  min-width: 0;
}

@media (min-width: 681px) {
  :deep(.mp-table) {
    min-width: 760px;
  }

  .num {
    font-size: 13px;
  }
}

@media (max-width: 680px) {
  :deep(.mp-table) {
    min-width: 0;
    font-size: 11px;
  }

  :deep(.mp-table th),
  :deep(.mp-table td) {
    padding: 8px 6px;
  }
}
</style>
