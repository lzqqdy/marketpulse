import { defineStore } from 'pinia'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { useAuthStore } from '@/features/auth/stores/auth'
import { useThemeStore } from './theme'

export type ColorMode = 'red_up' | 'green_up' | 'custom'

const defaultColors = { colorMode: 'red_up' as ColorMode, customUpColor: '#f6465d', customDownColor: '#0ecb81' }
type Preferences = typeof defaultColors & { hideAssets: boolean }

function luminance(hex: string) {
  if (hex.length === 4) hex = '#' + hex.slice(1).split('').map(c => c + c).join('')
  const [r, g, b] = [1, 3, 5].map(i => {
    const x = parseInt(hex.slice(i, i + 2), 16) / 255
    return x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

function contrast(a: string, b: string) {
  const x = luminance(a), y = luminance(b)
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05)
}

function badgeBackground(hex: string) {
  // Keep white digits and the preset fills. Only darken very pale badge backgrounds.
  return contrast(hex, '#ffffff') < 2 ? `color-mix(in srgb, ${hex} 60%, black)` : hex
}

function read(key: string | null): Preferences {
  const defaults = { ...defaultColors, hideAssets: false }
  if (!key) return { ...defaults, hideAssets: true }
  try {
    const saved = JSON.parse(localStorage.getItem(key) || '{}')
    const valid = (value: unknown) => typeof value === 'string' && /^#[0-9a-f]{6}$/i.test(value)
    return {
      hideAssets: saved.hideAssets === true,
      colorMode: saved.colorMode === 'green_up' || saved.colorMode === 'custom' ? saved.colorMode : 'red_up',
      customUpColor: valid(saved.customUpColor) ? saved.customUpColor : defaults.customUpColor,
      customDownColor: valid(saved.customDownColor) ? saved.customDownColor : defaults.customDownColor,
    }
  } catch {
    return { ...defaults, hideAssets: true }
  }
}

export const useDisplayStore = defineStore('display', () => {
  const auth = useAuthStore()
  const theme = useThemeStore()
  const key = computed(() => {
    if (!auth.isLoggedIn) return 'marketpulse:preferences:guest'
    return auth.user?.id ? 'marketpulse:preferences:' + auth.user.id : null
  })
  const pendingIdentity = computed(() => !key.value)
  const prefs = ref(read(key.value))
  const saveFailed = ref(false)
  let unsaved: Partial<Preferences> = {}
  watch(key, next => {
    unsaved = {}
    saveFailed.value = false
    prefs.value = read(next)
  }, { flush: 'sync' })

  function onStorage(event: StorageEvent) {
    if (key.value && event.key === key.value) {
      Object.assign(prefs.value, read(key.value), unsaved)
    }
  }
  window.addEventListener('storage', onStorage)
  onScopeDispose(() => window.removeEventListener('storage', onStorage))

  function update(change: Partial<Preferences>) {
    if (!key.value) return
    // A different tab may have saved a change before its storage event arrives.
    unsaved = { ...unsaved, ...change }
    Object.assign(prefs.value, { ...read(key.value), ...unsaved })
    try {
      localStorage.setItem(key.value, JSON.stringify(prefs.value))
      unsaved = {}
      saveFailed.value = false
    } catch {
      saveFailed.value = true
    }
  }

  const palette = computed(() => {
    const dark = theme.mode === 'dark'
    const css = getComputedStyle(document.documentElement)
    const red = css.getPropertyValue('--danger').trim() || (dark ? '#f6465d' : '#dc2626')
    const green = css.getPropertyValue('--ok').trim() || (dark ? '#0ecb81' : '#059669')
    const bg = css.getPropertyValue('--card').trim() || (dark ? '#1e2329' : '#ffffff')
    const { colorMode, customUpColor, customDownColor } = prefs.value
    const standard = [red, green]
    if (colorMode === 'green_up') return { colors: [green, red] }
    if (colorMode !== 'custom') return { colors: standard }
    const custom = [customUpColor, customDownColor]
    if (customUpColor.toLowerCase() === customDownColor.toLowerCase()) {
      return { colors: standard, warning: '涨跌颜色相同，暂用默认配色。' }
    }
    if (custom.some(color => contrast(color, bg) < 3)) {
      return { colors: standard, warning: '颜色与当前背景过于接近，暂用默认配色。' }
    }
    return { colors: custom }
  })
  const colorWarning = computed(() => palette.value.warning)
  const colors = computed(() => palette.value.colors)
  watch(colors, ([up, down]) => {
    const style = document.documentElement.style
    style.setProperty('--up', up)
    style.setProperty('--down', down)
    style.setProperty('--badge-up', badgeBackground(up))
    style.setProperty('--badge-down', badgeBackground(down))
  }, { immediate: true, flush: 'sync' })

  const hideAssets = computed(() => prefs.value.hideAssets)
  function toggleAssets() { update({ hideAssets: !hideAssets.value }) }
  function mask(value: string | number) { return hideAssets.value ? '••••••' : value }
  function resetColors() { update(defaultColors) }

  return { prefs, colors, colorWarning, hideAssets, pendingIdentity, saveFailed, update, toggleAssets, mask, resetColors }
})
