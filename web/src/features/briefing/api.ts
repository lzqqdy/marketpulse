export interface Issue {
  id: number
  edition: 'morning' | 'evening'
  cutoff: number
  unread?: boolean
}

export interface Quote {
  id: string
  name: string
  price: number
  change: number
  session?: string
}

export interface Personal {
  asOf: number
  total: number
  percent?: number
  delta?: number
  movers: { symbol: string; change: number; period?: 'day' | '24h' }[]
}

export interface Report extends Issue {
  summary?: string
  calendar?: { time: number; title: string }[]
  quotes: Quote[]
  breadth?: { up: number; down: number; sector?: string; sectorChange: number; flowName?: string; flow?: string }
  events: { id: string; title: string; description: string; symbol?: string; time: number }[]
  news: { title: string; provider: string; url?: string; time: number }[]
  personal?: Personal
}

export interface Subscription {
  morning: boolean
  evening: boolean
  inApp: boolean
  pushPlus: boolean
  includeHoldings: boolean
  pushAmounts: boolean
}

async function request<T>(token: string, path: string, method = 'GET', data?: Subscription): Promise<T> {
  const res = await fetch('/api/v1/briefings' + path, {
    method,
    headers: {
      ...(token && { Authorization: 'Bearer ' + token }),
      ...(data && { 'Content-Type': 'application/json' }),
    },
    body: data && JSON.stringify(data),
  })
  if (!res.ok) {
    const body = await res.json().catch(() => null)
    throw new Error(body?.error?.message || '日报服务暂不可用')
  }
  return res.json()
}

export const briefing = {
  issues(token: string, before = 0, edition?: Issue['edition']) {
    const query = new URLSearchParams()
    if (before) query.set('before', String(before))
    if (edition) query.set('edition', edition)
    return request<Issue[]>(token, query.size ? '?' + query.toString() : '')
  },
  get: (token: string, id: number) => request<Report>(token, '/' + id),
  unread: (token: string) => request<{ count: number }>(token, '/unread'),
  read: (token: string, id: number) => request(token, '/' + id + '/read', 'POST'),
  preview: (token: string) => request<Personal | null>(token, '/preview'),
  subscription: (token: string) => request<Subscription>(token, '/subscription'),
  save: (token: string, data: Subscription) => request<Subscription>(token, '/subscription', 'PUT', data),
}
