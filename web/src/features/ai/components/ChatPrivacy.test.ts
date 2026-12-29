// @vitest-environment happy-dom
import { createPinia } from 'pinia'
import { createApp, nextTick, type App } from 'vue'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { useAuthStore } from '@/features/auth/stores/auth'
import { useDisplayStore } from '@/stores/display'
import { listMessages, streamChat } from '../api'
import ChatDrawer from './ChatDrawer.vue'

vi.mock('vue-router', () => ({ useRouter: () => ({}) }))
vi.mock('../api', () => ({ listConversations: async () => ({ items: [] }), listMessages: vi.fn(), streamChat: vi.fn() }))
let app: App
const settle = () => vi.advanceTimersByTimeAsync(0)
const click = (selector: string) => document.querySelector<HTMLButtonElement>(selector)!.click()
const result = {
  name: 'get_portfolio_overview', ok: true,
  evidence: [{ id: 'ev1', kind: 'get_portfolio_overview', source: 'portfolio', status: 'ok' as const,
    asOf: '', fetchedAt: '', expiresAt: '', facts: { holdings: [{ quantity: 7.321 }] } }],
}
beforeEach(() => {
  vi.useFakeTimers()
  localStorage.clear()
  const pinia = createPinia()
  useAuthStore(pinia).$patch({ token: 'test', user: { id: 1 } })
  useDisplayStore(pinia).update({ hideAssets: true })
  app = createApp(ChatDrawer).use(pinia)
  app.component('RouterLink', () => null)
})
afterEach(() => {
  app.unmount()
  document.body.replaceChildren()
  localStorage.clear()
  vi.useRealTimers()
})

it('hides historical asset answers, follow-ups and facts, and resets temporary viewing on close', async () => {
  localStorage.setItem('marketpulse-ai-conversation-id', 'history')
  vi.mocked(listMessages).mockResolvedValue({ conversationId: 'history', messages: [
    { id: 1, role: 'assistant', content: '普通行情', createdAt: '' },
    { id: 2, role: 'assistant', content: '资产 86415', metadata: { toolResults: [result] }, createdAt: '' },
    { id: 3, role: 'assistant', content: '上次余额 86415', createdAt: '' },
  ] })
  app.mount(document.body.appendChild(document.createElement('div')))
  click('.ai-fab')
  await settle()
  expect(document.body.textContent).toContain('普通行情')
  expect(document.body.textContent).not.toMatch(/86415|7\.321/)
  click('[data-message-id="2"] .copy-btn')
  await nextTick()
  expect(document.body.textContent).toContain('资产 86415')
  expect(document.body.textContent).toContain('7.321')
  expect(document.body.textContent).not.toContain('上次余额')
  click('.ai-backdrop')
  await settle()
  click('.ai-fab')
  await settle()
  expect(document.body.textContent).not.toMatch(/86415|7\.321/)
})

it('masks a live portfolio answer and its trace until explicitly revealed', async () => {
  vi.mocked(streamChat).mockImplementation(async function* () {
    yield { event: 'tool_start', data: { name: result.name } }
    yield { event: 'tool_result', data: result }
    yield { event: 'token', data: { text: '资产 86415' } }
    yield { event: 'done', data: { finishReason: 'stop' } }
  })
  app.mount(document.body.appendChild(document.createElement('div')))
  click('.ai-fab')
  await settle()
  click('.chip')
  await settle()
  expect(document.body.textContent).toContain('临时查看本条')
  expect(document.body.textContent).not.toMatch(/86415|7\.321/)
  useDisplayStore().toggleAssets()
  await nextTick()
  expect(document.body.textContent).toContain('86415')
  expect(document.body.textContent).toContain('7.321')
})
