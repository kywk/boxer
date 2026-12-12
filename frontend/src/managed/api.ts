export interface Workspace { id: string; name: string; role: string }
export interface Flow { flowId: string; name: string; activeRevision: number | null }
export interface Operation { id: string; method: string; path: string }
export interface Service { id: string; name: string; operations: Operation[] }
export interface Draft {
  draftVersion: number
  name: string
  trigger: { method: string; host: string; path: string }
  steps: { id: string; operationRef: string }[]
  response: { status: number; headers: Record<string, string>; body: Record<string, string> }
}
export interface Revision { revision: number; planHash: string }
export interface Deployment { deploymentId: string; revision: number; status: string; nodes?: unknown; error?: unknown }

export const root = '/api/v1/workspaces'
export async function request<T>(path: string, body?: unknown, headers: Record<string, string> = {}) {
  const response = await fetch(path, body === undefined ? { cache: 'no-store' } : {
    method: headers['If-Match'] ? 'PUT' : 'POST',
    headers: { 'Content-Type': 'application/json', ...headers },
    body: JSON.stringify(body),
  })
  const data = await response.json().catch(() => null)
  if (!response.ok || data === null) {
    const detail = response.status === 412
      ? '草稿已被其他人更新。本機修改仍保留，請先複製再重新載入。'
      : data?.message || '管理 API 無法使用，請確認服務已啟動。'
    throw new Error([response.status, detail, data?.traceId, data?.issues?.length ? JSON.stringify(data.issues) : ''].join(' '))
  }
  return { data: data as T, etag: response.headers.get('ETag') }
}
