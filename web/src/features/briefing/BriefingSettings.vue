<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useAuthStore } from '@/features/auth/stores/auth'
import { briefing, type Subscription } from './api'
import BriefingDrawer from './BriefingDrawer.vue'

defineProps<{ portfolio: boolean }>()
const auth = useAuthStore()
const form = ref<Subscription>()
const busy = ref(false)
const preview = ref(false)
const message = ref('')
const error = ref('')

watch(form, data => {
  message.value = error.value = ''
  if (data && (!data.pushPlus || !data.includeHoldings)) data.pushAmounts = false
}, { deep: true, flush: 'sync' })

async function load(save = false) {
  busy.value = true
  message.value = error.value = ''
  try {
    if (save && form.value) {
      form.value = await briefing.save(auth.token, form.value)
      message.value = form.value.morning || form.value.evening ? '已保存，从下一期开始生效' : '已关闭日报订阅'
    } else {
      form.value = await briefing.subscription(auth.token)
    }
  } catch (e) {
    error.value = e instanceof Error ? e.message : '操作失败，请重试'
  } finally {
    busy.value = false
  }
}

onMounted(() => void load())
</script>

<template>
  <section class="settings">
    <h2>观澜日报</h2>
    <p>每天两期，按北京时间推送。关闭订阅后，仍可从首页查阅往期。</p>
    <form v-if="form" @submit.prevent="load(true)">
      <fieldset :disabled="busy">
        <legend>接收时段</legend>
        <label><input v-model="form.morning" type="checkbox" />早报 · 08:00 <small>隔夜市场、美股收盘</small></label>
        <label><input v-model="form.evening" type="checkbox" />晚报 · 20:00 <small>日间市场、A 股和港股收盘</small></label>
      </fieldset>
      <fieldset :disabled="busy">
        <legend>接收渠道</legend>
        <label><input v-model="form.inApp" type="checkbox" />站内提醒 <small>在首页日报入口显示未读</small></label>
        <label><input v-model="form.pushPlus" type="checkbox" />微信 · PushPlus</label>
        <p v-if="form.pushPlus && !auth.user?.wechatPushToken">
          请先在 <RouterLink to="/user/profile">账户资料</RouterLink> 绑定 PushPlus Token。
        </p>
      </fieldset>
      <fieldset v-if="portfolio || form.includeHoldings" :disabled="busy">
        <legend>个人资产</legend>
        <label><input v-model="form.includeHoldings" type="checkbox" />附上资产变化和持仓表现</label>
        <p>仅使用资产中心数据，不参与 AI 摘要。站内金额默认隐藏，微信仅展示变化比例与持仓标的。</p>
        <label v-if="form.includeHoldings && form.pushPlus">
          <input v-model="form.pushAmounts" type="checkbox" />允许将资产金额发送到微信 <small>更换 Token 后需重新勾选</small>
        </label>
      </fieldset>
      <div class="actions">
        <button type="submit" :disabled="busy">保存订阅</button>
        <button type="button" :disabled="busy" @click="preview = true">预览日报</button>
        <span role="status">{{ message }}</span>
      </div>
    </form>
    <p v-else-if="busy">正在读取订阅…</p>
    <p v-if="error" role="alert">{{ error }} <button v-if="!form" @click="load()">重试</button></p>
    <BriefingDrawer v-if="preview && form" :preview="form" @close="preview = false" />
  </section>
</template>

<style scoped>
.settings { background: var(--card); border-radius: 8px; padding: 20px; font-size: 14px; }
h2 { font-size: 17px; margin: 0; }
p, small, [role=status] { color: var(--muted); font-size: 12px; line-height: 1.7; }
fieldset { border: 0; border-top: 1px solid var(--line); display: grid; gap: 12px; padding: 14px 0 24px; margin: 14px 0 0; min-width: 0; }
legend { font-weight: 600; padding: 0 12px 0 0; }
label { display: flex; align-items: center; gap: 9px; cursor: pointer; flex-wrap: wrap; }
input { accent-color: var(--coin); width: 16px; height: 16px; margin: 0; }
fieldset p { margin: 0 0 0 25px; }
a { color: var(--coin); }
.actions { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
button { border: 1px solid var(--line); color: var(--text); background: transparent; padding: 9px 16px; border-radius: 6px; cursor: pointer; }
button[type=submit] { background: var(--coin); border-color: transparent; color: #191919; font-weight: 600; }
[role=alert] { color: var(--danger); }
</style>
