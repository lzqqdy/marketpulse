// @vitest-environment happy-dom
import { createPinia, setActivePinia } from 'pinia'
import { createApp, nextTick } from 'vue'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { useAuthStore } from '@/features/auth/stores/auth'
import type { User } from '@/features/auth/types/user'
import DisplayPreferences from '@/components/DisplayPreferences.vue'
import QuoteTable from '@/features/market/components/QuoteTable.vue'
import { createMockSnapshot } from '@/features/market/mock/data'
import { useMarketStore } from '@/features/market/stores/market'
import { useDisplayStore } from './display'
import { useThemeStore } from './theme'

beforeEach(() => {
  localStorage.clear()
  setActivePinia(createPinia())
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  document.documentElement.removeAttribute('style')
  document.body.replaceChildren()
  localStorage.clear()
})

it('restores preferences separately for guest and each account, including a page reload', () => {
  const auth = useAuthStore()
  const display = useDisplayStore()
  display.update({ colorMode: 'green_up' })
  auth.token = 'first'
  auth.user = { id: 1 } as User
  expect(display.prefs.colorMode).toBe('red_up')
  display.update({ hideAssets: true, colorMode: 'custom', customUpColor: '#33aaff' })
  auth.user = { id: 2 } as User
  expect(display.hideAssets).toBe(false)
  expect(display.prefs.colorMode).toBe('red_up')
  auth.token = ''
  expect(display.prefs.colorMode).toBe('green_up')
  expect(display.hideAssets).toBe(false)
  setActivePinia(createPinia())
  useAuthStore().$patch({ token: 'first', user: { id: 1 } })
  expect(useDisplayStore().hideAssets).toBe(true)
  expect(document.documentElement.style.getPropertyValue('--up')).toBe('#33aaff')
  expect(Object.keys(JSON.parse(localStorage.getItem('marketpulse:preferences:1')!)).sort())
    .toEqual(['colorMode', 'customDownColor', 'customUpColor', 'hideAssets'])
})

it('rejects invalid stored colours and tolerates broken JSON', () => {
  localStorage.setItem('marketpulse:preferences:guest', '{')
  const display = useDisplayStore()
  expect(display.prefs.colorMode).toBe('red_up')
  localStorage.setItem('marketpulse:preferences:1', JSON.stringify({ colorMode: 'custom', customUpColor: 'invalid', hideAssets: true }))
  useAuthStore().$patch({ token: 'first', user: { id: 1 } })
  expect(display.hideAssets).toBe(true)
  expect(display.prefs.customUpColor).toBe('#f6465d')
})

it('updates both trend colours immediately and resets the palette without unhiding amounts', async () => {
  useDisplayStore().update({ hideAssets: true })
  const app = createApp(DisplayPreferences)
  app.mount(document.body.appendChild(document.createElement('div')))
  const style = document.documentElement.style
  const click = (text: string) => Array.from(document.querySelectorAll('button')).find(b => b.textContent === text)!.click()
  try {
    expect(document.querySelector('dialog [role=switch]')).toBeNull()
    expect(document.querySelector('dialog')?.textContent).not.toContain('资产金额')
    click('绿涨红跌')
    expect(style.getPropertyValue('--up')).toBe('#0ecb81')
    expect(style.getPropertyValue('--down')).toBe('#f6465d')
    click('自定义')
    await nextTick()
    const input = document.querySelector<HTMLInputElement>('[aria-label="下跌颜色"]')!
    input.value = '#abcdef'
    input.dispatchEvent(new Event('input'))
    expect(style.getPropertyValue('--down')).toBe('#abcdef')
    input.value = '#f6465d'
    input.dispatchEvent(new Event('input'))
    await nextTick()
    expect(document.querySelector('[role=status]')?.textContent).toContain('涨跌颜色相同')
    click('恢复默认配色')
    expect(useDisplayStore().prefs.colorMode).toBe('red_up')
    expect(useDisplayStore().hideAssets).toBe(true)
  } finally {
    app.unmount()
  }
})

it('merges writes from other tabs even before storage events and only listens to the active user', () => {
  useAuthStore().$patch({ token: 'first', user: { id: 1 } })
  const display = useDisplayStore()
  const key = 'marketpulse:preferences:1'
  localStorage.setItem(key, JSON.stringify({ hideAssets: true }))
  display.update({ colorMode: 'green_up' })
  expect(JSON.parse(localStorage.getItem(key)!)).toMatchObject({ hideAssets: true, colorMode: 'green_up' })
  localStorage.setItem(key, JSON.stringify({ hideAssets: false }))
  window.dispatchEvent(new StorageEvent('storage', { key: 'marketpulse:preferences:2' }))
  expect(display.hideAssets).toBe(true)
  window.dispatchEvent(new StorageEvent('storage', { key }))
  expect(display.hideAssets).toBe(false)
  expect(display.prefs.colorMode).toBe('red_up')
  display.$dispose()
})

it('keeps unsaved privacy changes, warns and retries without losing them on a colour change', async () => {
  const display = useDisplayStore()
  const app = createApp(DisplayPreferences)
  app.mount(document.body.appendChild(document.createElement('div')))
  try {
    vi.stubGlobal('localStorage', {
      getItem: localStorage.getItem.bind(localStorage),
      setItem() { throw new DOMException('No space', 'QuotaExceededError') },
    })
    display.toggleAssets()
    await nextTick()
    expect(display.saveFailed).toBe(true)
    expect(display.hideAssets).toBe(true)
    expect(document.querySelector('[role=alert]')?.textContent).toContain('偏好保存失败')
    vi.unstubAllGlobals()
    display.update({ colorMode: 'green_up' })
    expect(display.saveFailed).toBe(false)
    expect(JSON.parse(localStorage.getItem('marketpulse:preferences:guest')!).hideAssets).toBe(true)
  } finally {
    app.unmount()
  }
})

it('keeps the daily and 24h percentage text white across quote rows and palettes', () => {
  const display = useDisplayStore()
  useMarketStore().snapshot = createMockSnapshot()
  const app = createApp(QuoteTable)
  const root = document.body.appendChild(document.createElement('div'))
  try {
    app.mount(root)
    const badges = root.querySelectorAll('.badge')
    expect(root.querySelector('.coin-label')?.textContent).toBe('BTC')
    expect(badges.length).toBeGreaterThan(2)
    const checkWhite = () => {
      for (const badge of badges) expect(getComputedStyle(badge).color).toBe('#fff')
    }
    checkWhite()
    expect(getComputedStyle(badges[0]).backgroundColor).toBe('#f6465d')
    display.update({ colorMode: 'green_up' })
    checkWhite()
    expect(getComputedStyle(badges[0]).backgroundColor).toBe('#0ecb81')
    display.update({ colorMode: 'custom', customUpColor: '#ffff00', customDownColor: '#4488ff' })
    checkWhite()
    expect(document.documentElement.style.getPropertyValue('--badge-up')).toContain('color-mix')
    expect(display.colors[0]).toBe('#ffff00')
    useThemeStore().setMode('light')
    checkWhite()
  } finally {
    app.unmount()
  }
})

it('checks custom colours again on theme changes', () => {
  const display = useDisplayStore()
  display.update({ colorMode: 'custom', customUpColor: '#000000', customDownColor: '#884400' })
  expect(display.colorWarning).toContain('背景')
  expect(display.colors).toEqual(['#f6465d', '#0ecb81'])
  useThemeStore().setMode('light')
  expect(display.colorWarning).toBeUndefined()
  expect(display.colors).toEqual(['#000000', '#884400'])
  display.update({ customUpColor: '#ffffff' })
  expect(display.colorWarning).toContain('背景')
  expect(display.colors).toEqual(['#dc2626', '#059669'])
})
