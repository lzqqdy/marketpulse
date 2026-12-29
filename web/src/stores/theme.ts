import { defineStore } from 'pinia'
import { ref } from 'vue'

export type ThemeMode = 'dark' | 'light'

const STORAGE_KEY = 'marketpulse-theme'

function savedTheme(): ThemeMode {
  if (typeof window === 'undefined') return 'dark'
  return window.localStorage.getItem(STORAGE_KEY) === 'light' ? 'light' : 'dark'
}

function applyTheme(mode: ThemeMode) {
  if (typeof document === 'undefined') return
  document.documentElement.dataset.theme = mode
}

export const useThemeStore = defineStore('theme', () => {
  const mode = ref<ThemeMode>(savedTheme())
  const saveFailed = ref(false)

  function setMode(next: ThemeMode) {
    applyTheme(next)
    mode.value = next
    try {
      window.localStorage.setItem(STORAGE_KEY, next)
      saveFailed.value = false
    } catch {
      saveFailed.value = true
    }
  }

  function toggle() {
    setMode(mode.value === 'dark' ? 'light' : 'dark')
  }

  applyTheme(mode.value)

  return {
    mode,
    saveFailed,
    setMode,
    toggle,
  }
})
