import { afterEach, expect, it, vi } from 'vitest'
import { useScreenWakeLock } from './useScreenWakeLock'

let mount: () => void
let unmount: () => void
vi.mock('vue', () => ({
  onMounted: (fn: () => void) => { mount = fn },
  onUnmounted: (fn: () => void) => { unmount = fn },
}))

afterEach(() => vi.unstubAllGlobals())

it('releases a pending screen lock if the dashboard unmounts during acquisition', async () => {
  const lock = Object.assign(new EventTarget(), { release: vi.fn(async () => {}) })
  const request = vi.fn(async () => lock)
  vi.stubGlobal('navigator', { wakeLock: { request } })
  vi.stubGlobal('document', Object.assign(new EventTarget(), { visibilityState: 'visible' }))
  vi.stubGlobal('window', new EventTarget())

  useScreenWakeLock()
  mount()
  window.dispatchEvent(new Event('focus'))
  unmount()
  await Promise.resolve()

  expect(request).toHaveBeenCalledTimes(1)
  expect(request).toHaveBeenCalledWith('screen')
  expect(lock.release).toHaveBeenCalledTimes(1)
})
