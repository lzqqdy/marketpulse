<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useAuthStore } from '@/features/auth/stores/auth'
import { createRule, deleteRule, listRules, updateRule } from '@/features/alerts/api'
import type { AlertRule } from '@/features/alerts/types'
import { liveTrigger } from '@/features/alerts/useAlertsStream'
import { useChartStore } from '../stores/chart'
import { baseId, priceRules } from '../utils/instrument'

const auth = useAuthStore()
const chart = useChartStore()
const rules = ref<AlertRule[]>([])
const editing = ref<AlertRule | null>(null)
const target = ref('')
const pending = ref(false)
const loading = ref(false)
const loadError = ref('')
const error = ref('')
const message = ref('')
const kind = chart.kind
const id = chart.instrumentId
const assetType = kind === 'crypto' ? 'spot' : kind
const current = computed(() => chart.lastPrice ?? 0)
const price = computed(() => Number(target.value))
const direction = computed(() => price.value > current.value ? 1 : 2)
const valid = computed(() => !chart.indexStale && current.value > 0 && Number.isFinite(price.value)
  && price.value > 0 && current.value !== price.value
  && (!editing.value || direction.value === editing.value.ruleType))
const canSave = computed(() => valid.value && !pending.value && !loading.value && !loadError.value)
const fired = new Set<number>()
let version = 0

function edit(ruleId?: number) {
  editing.value = rules.value.find(r => r.id === ruleId) ?? null
  target.value = String(editing.value?.params.target ?? '')
  message.value = ''
  error.value = ''
}

function setActiveRules(items: AlertRule[]) {
  rules.value = priceRules(items, kind, id).filter(r => r.frequency !== 'once' || !fired.has(r.id))
  if (editing.value && !rules.value.some(r => r.id === editing.value?.id)) {
    edit()
    message.value = '该提醒已失效，请重新设置'
  }
}

// The server pushes the notification before disabling the rule. Don't let a late response restore it.
watch(liveTrigger, trigger => {
  if (!trigger) return
  fired.add(trigger.ruleId)
  if (rules.value.some(r => r.id === trigger.ruleId && r.frequency === 'once')) setActiveRules(rules.value)
}, { flush: 'sync' })

async function load(background = false) {
  const token = auth.token
  const request = ++version
  if (!background) loading.value = true
  try {
    const all: AlertRule[] = []
    let page = 1
    while (true) {
      const res = await listRules(token, { assetType, status: 'active', symbol: baseId(kind, id), page, pageSize: 100 })
      if (request !== version) return
      all.push(...(res.items ?? []))
      if (!res.items?.length || all.length >= res.total) break
      page++
    }
    setActiveRules(all)
    loadError.value = ''
  } catch (e) {
    if (request === version) loadError.value = e instanceof Error ? e.message : '提醒加载失败'
  } finally {
    if (request === version) loading.value = false
  }
}

watch(() => auth.token, (token, _, onCleanup) => {
  rules.value = []
  fired.clear()
  pending.value = loading.value = false
  loadError.value = ''
  edit()
  if (!token) return
  void load()
  // Reconcile missed notifications and rules delivered only by email or PushPlus.
  const timer = setInterval(() => {
    if (!pending.value && !loading.value && rules.value.some(r => r.frequency === 'once')) void load(true)
  }, 30000)
  onCleanup(() => {
    clearInterval(timer)
    version++
  })
}, { immediate: true })

async function save() {
  if (!canSave.value) return
  const request = ++version
  const token = auth.token
  const updating = editing.value
  const params = { target: price.value }
  pending.value = true
  error.value = message.value = ''
  try {
    const rule = updating
      ? await updateRule(token, updating.id, { params })
      : await createRule(token, { assetType, symbol: id, ruleType: direction.value, params, channels: ['in_app'], frequency: 'once' })
    if (request !== version) return
    setActiveRules([rule, ...rules.value.filter(r => r.id !== rule.id)])
    edit()
    message.value = rules.value.some(r => r.id === rule.id)
      ? (updating ? '已更新提醒' : '已添加站内提醒')
      : '该提醒已失效，请重新设置'
  } catch (e) {
    if (request === version) error.value = e instanceof Error ? e.message : '保存失败'
  } finally {
    if (request === version) pending.value = false
  }
}

async function remove(rule: AlertRule) {
  if (pending.value || loading.value || !window.confirm('删除这条价格提醒？')) return
  const request = ++version
  pending.value = true
  try {
    await deleteRule(auth.token, rule.id)
    if (request !== version) return
    rules.value = rules.value.filter(r => r.id !== rule.id)
    edit()
    message.value = '已删除提醒'
  } catch (e) {
    if (request === version) error.value = e instanceof Error ? e.message : '删除失败'
  } finally {
    if (request === version) pending.value = false
  }
}

defineExpose({ rules, edit })
</script>

<template>
  <form class="quick-price" @submit.prevent="save">
    <label for="instrument-price">{{ editing ? '修改提醒' : '目标价格' }} · {{ chart.indexStale ? '缓存价' : '现价' }} {{ current || '暂无' }}</label>
    <input id="instrument-price" v-model="target" required type="text" inputmode="decimal"
      placeholder="输入目标价格" autocomplete="off" :disabled="loading || pending" @input="message = ''">
    <small v-if="chart.indexStale">报价已过期，更新后可设置提醒</small>
    <small v-else-if="editing && target && !valid">请保持原方向，目标价须{{ editing.ruleType === 1 ? '高于' : '低于' }}现价</small>
    <small v-else-if="target && !valid">请输入大于零且不同于现价的目标价格</small>
    <small v-else>
      <template v-if="valid">{{ direction === 1 ? '上涨至' : '下跌至' }} {{ price }} · </template>
      {{ editing ? '保留原渠道和频率' : '站内提醒 · 仅一次' }}
    </small>
    <div class="actions">
      <button type="submit" :disabled="!canSave">{{ editing ? '保存修改' : '添加提醒' }}</button>
      <button v-if="editing" type="button" :disabled="pending" @click="edit()">取消</button>
    </div>
    <div v-if="loadError" role="alert">{{ loadError }} <button type="button" :disabled="pending || loading" @click="load()">重试</button></div>
    <div v-else-if="error" role="alert">{{ error }}</div>
    <small v-if="message || loading" role="status">{{ loading ? '加载中…' : message }}</small>
    <div v-for="rule in rules" :key="rule.id" class="rule">
      <span>{{ rule.ruleType === 1 ? '≥' : '≤' }} {{ rule.params.target }}</span>
      <button type="button" :disabled="pending" @click="edit(rule.id)">修改</button>
      <button type="button" :disabled="pending || loading" @click="remove(rule)">删除</button>
    </div>
  </form>
</template>

<style scoped>
.quick-price { display: grid; gap: 7px; }
input, button { border: 1px solid var(--line); background: var(--card-soft); border-radius: 7px; padding: 9px; color: var(--text); }
input { width: 100%; min-width: 0; font-size: 16px; }
small { font-size: 12px; color: var(--muted); }
[role=alert] { color: var(--danger); }
.actions, .rule { display: flex; gap: 6px; align-items: center; }
.rule { border-top: 1px solid var(--line); padding-top: 6px; }
.rule span, button[type=submit] { flex: 1; }
button { cursor: pointer; white-space: nowrap; }
button[type=submit] { background: var(--accent); color: var(--btn-fg-on-accent); }
button:disabled { cursor: default; opacity: .55; }
</style>
