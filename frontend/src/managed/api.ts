export interface Workspace { id: string; name: string; role: string }
export interface Flow { flowId: string; name: string; activeRevision: number | null }
export interface Operation { id: string; method: string; path: string; mode?: 'gateway' | 'direct'; credentialRef?: string }
export interface Profile { id: string; name: string; type: string }
export interface Service { id: string; name: string; operations: Operation[] }
export interface Draft {
  draftVersion: number
  name: string
  trigger: { method: string; host: string; path: string }
  steps: {
    id: string
    operationRef: string
    optional?: boolean
    fallback?: unknown
    maxAttempts?: number
    timeoutMs?: number
    delayMs?: number
  }[]
  program?: unknown[]
  onError?: unknown[]
  response: { status: number; headers: Record<string, string>; body: Record<string, string> }
}
export interface Revision { revision: number; planHash: string }
export interface Deployment { deploymentId: string; revision: number; status: string; nodes?: unknown; error?: unknown }

export const root = '/api/v1/workspaces'
export class ApiError extends Error {
  readonly status: number
  readonly path: string
  constructor(message: string, status: number, path: unknown) {
    super(message)
    this.status = status
    this.path = typeof path === 'string' && /^[a-zA-Z0-9_.[\]-]{1,128}$/.test(path) ? path : ''
  }
}

export async function request<T>(path: string, body?: unknown, headers: Record<string, string> = {}, method?: 'DELETE' | 'PUT') {
  const response = await fetch(path, body === undefined ? { cache: 'no-store', method } : {
    method: method ?? (headers['If-Match'] ? 'PUT' : 'POST'),
    headers: { 'Content-Type': 'application/json', ...headers },
    body: JSON.stringify(body),
  })
  const data = await response.json().catch(() => null)
  if (!response.ok || (data === null && response.status !== 204)) {
    const detail = response.status === 403 ? '缺少權限或操作授權已失效，請向工作區管理員確認。'
      : response.status === 412
      ? '草稿已被其他人更新。本機修改仍保留，請先複製再重新載入。'
      : data?.message || '管理 API 無法使用，請確認服務已啟動。'
    throw new ApiError([response.status, detail, data?.traceId, data?.issues?.length ? JSON.stringify(data.issues) : ''].join(' '), response.status, data?.issues?.[0]?.path)
  }
  return { data: data as T, etag: response.headers.get('ETag') }
}
