import { onMounted, onUnmounted } from 'vue'

export function useScreenWakeLock() {
  let sentinel: WakeLockSentinel | null = null
  let requesting = false
  let disposed = false

  async function requestWakeLock() {
    if (disposed || document.visibilityState !== 'visible') return
    if (!navigator.wakeLock || sentinel || requesting) return

    requesting = true
    try {
      const lock = await navigator.wakeLock.request('screen')
      if (disposed || document.visibilityState !== 'visible') {
        await lock.release()
        return
      }
      sentinel = lock
      sentinel.addEventListener('release', handleRelease)
    } catch {
      sentinel = null
    } finally {
      requesting = false
    }
  }

  function handleRelease() {
    sentinel?.removeEventListener('release', handleRelease)
    sentinel = null
  }

  function handleVisibilityChange() {
    if (document.visibilityState === 'visible') {
      void requestWakeLock()
    }
  }

  onMounted(() => {
    void requestWakeLock()
    document.addEventListener('visibilitychange', handleVisibilityChange)
    window.addEventListener('pageshow', requestWakeLock)
    window.addEventListener('focus', requestWakeLock)
  })

  onUnmounted(() => {
    disposed = true
    document.removeEventListener('visibilitychange', handleVisibilityChange)
    window.removeEventListener('pageshow', requestWakeLock)
    window.removeEventListener('focus', requestWakeLock)
    const current = sentinel
    sentinel = null
    current?.removeEventListener('release', handleRelease)
    if (current && !current.released) {
      void current.release().catch(() => {})
    }
  })
}
