<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { X } from '@lucide/vue'
import { useThemeStore } from '@/stores/theme'
import { useDisplayStore } from '@/stores/display'

defineEmits<{ close: [] }>()
const dialog = ref<HTMLDialogElement>()
const theme = useThemeStore()
const display = useDisplayStore()
const modes = [
  { id: 'red_up', label: '红涨绿跌' },
  { id: 'green_up', label: '绿涨红跌' },
  { id: 'custom', label: '自定义' },
] as const
onMounted(() => dialog.value?.showModal())
</script>

<template>
  <Teleport to="body">
    <dialog ref="dialog" aria-label="显示偏好" @close="$emit('close')" @click.self="dialog?.close()">
      <div class="content">
        <header><h2>显示偏好</h2><button aria-label="关闭" @click="dialog?.close()"><X :size="18" /></button></header>
        <section>
          <h3>外观模式</h3>
          <div class="options">
            <button :aria-pressed="theme.mode === 'dark'" @click="theme.setMode('dark')">深色</button>
            <button :aria-pressed="theme.mode === 'light'" @click="theme.setMode('light')">浅色</button>
          </div>
        </section>
        <section>
          <div class="row">
            <h3>涨跌颜色</h3>
            <button class="reset" :disabled="display.pendingIdentity" @click="display.resetColors">恢复默认配色</button>
          </div>
          <div class="options">
            <button v-for="mode in modes" :key="mode.id" :aria-pressed="display.prefs.colorMode === mode.id"
              :disabled="display.pendingIdentity" @click="display.update({ colorMode: mode.id })">{{ mode.label }}</button>
          </div>
          <div class="samples">
            <label>
              <input v-if="display.prefs.colorMode === 'custom'" type="color" aria-label="上涨颜色"
                :value="display.prefs.customUpColor" @input="display.update({ customUpColor: ($event.target as HTMLInputElement).value })" />
              <span style="color: var(--up)">上涨 +2.35%</span>
            </label>
            <label>
              <input v-if="display.prefs.colorMode === 'custom'" type="color" aria-label="下跌颜色"
                :value="display.prefs.customDownColor" @input="display.update({ customDownColor: ($event.target as HTMLInputElement).value })" />
              <span style="color: var(--down)">下跌 -1.28%</span>
            </label>
          </div>
          <small v-if="display.colorWarning" role="status">{{ display.colorWarning }}</small>
        </section>
        <label class="row privacy">隐藏资产金额
          <input type="checkbox" role="switch" :checked="display.hideAssets" :disabled="display.pendingIdentity" @change="display.toggleAssets" />
        </label>
        <small v-if="display.pendingIdentity" role="status">正在确认账号，资产金额已隐藏。</small>
        <small v-else-if="display.saveFailed || theme.saveFailed" role="alert">偏好保存失败，仅本次浏览有效。</small>
        <small v-else>偏好自动保存在当前浏览器。隐藏金额不影响微信推送设置。</small>
      </div>
    </dialog>
  </Teleport>
</template>

<style scoped>
dialog {
  width: min(360px, calc(100% - 28px));
  padding: 0;
  color: var(--text);
  background: var(--panel);
  border: 1px solid var(--line);
  border-radius: 14px;
}
dialog::backdrop { background: var(--modal-backdrop); }
.content { display: grid; padding: 18px; gap: 16px; font-size: 13px; }
header, .row, label, .samples { display: flex; align-items: center; justify-content: space-between; gap: 6px; }
h2, h3 { margin: 0; color: var(--text-strong); }
h2 { font-size: 16px; }
h3 { font-size: 13px; }
button, input { cursor: pointer; }
button { display: grid; place-items: center; border: 0; padding: 6px; color: var(--muted); background: transparent; font-size: 13px; }
button:hover { color: var(--text); }
.reset { font-size: 12px; padding-right: 0; }
.options { display: flex; gap: 4px; padding: 4px; background: var(--bg); border-radius: 8px; margin-top: 8px; }
.options button { flex: 1; border-radius: 6px; padding: 9px 2px; }
.options button[aria-pressed=true] { background: var(--card); color: var(--coin); font-weight: 600; }
.samples { justify-content: space-around; flex-wrap: wrap; margin-top: 12px; font-variant-numeric: tabular-nums; }
input[type=color] { width: 32px; height: 30px; border: 0; background: none; padding: 0; }
.privacy { border-top: 1px solid var(--line); padding-top: 16px; cursor: pointer; }
.privacy input { width: 18px; height: 18px; accent-color: var(--coin); }
small { font-size: 12px; line-height: 1.6; color: var(--muted); }
small[role] { display: block; color: var(--warning); }
</style>
