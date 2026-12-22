import { t } from '../i18n/index.ts'

export type Workspace = { id: string; name: string; role: string }
export type Binding = { targetId: string; instanceId: string; routeId: string; flowId: string }
export type Snapshot = Binding & {
  mode: string; capabilities: string[]; restrictions: string[]
  baseline: string; baseRevision: string; environmentVersion: string; sourceYaml?: string
}
export type Draft = { sourceYaml: string; baseRevision: string; draftVersion: string; diagnostics: unknown[] }
export type Revision = { revisionId: string; actor: string; recordedAt: string }
export type Preview = {
  publishable: boolean; previewId?: string; expiresAt?: string; artifactHash?: string
  diff: { nodeId: string; field: string; before: unknown; after: unknown }[]
  issues: unknown[]; tests?: unknown
}
export type Job = { deploymentId: string; status: string; flowId?: string; targetId?: string; instanceId?: string; routeId?: string; actions?: string[] }

const known = [401, 403, 404, 409, 412, 422, 428, 503] as const
const message = (status: number) =>
  t((known as readonly number[]).includes(status) ? `api.${status as typeof known[number]}` : 'api.failed')
export class ApiError extends Error {
  readonly status: number
  constructor(status: number, detail = '') {
    super([status, message(status), detail].join(' '))
    this.status = status
  }
}

export function segment(id: string) {
  if (!id || id === '.' || id === '..') throw new Error(t('api.invalidId'))
  return encodeURIComponent(id)
}

export function management() {
  let csrf = ''
  async function request<T>(path: string, body?: object, headers: Record<string, string> = {}) {
    if (body && !csrf) throw new Error(t('api.noCsrf'))
    const draft = /^\/[^/]+\/flows\/[^/]+\/draft$/.test(path)
    const response = await fetch('/api/v2/workspaces' + path, {
      mode: 'same-origin', credentials: 'same-origin', redirect: 'error', cache: 'no-store',
      signal: AbortSignal.timeout(30000),
      method: !body ? 'GET' : draft ? 'PUT' : 'POST',
      headers: body ? { ...headers, 'Content-Type': 'application/json', 'X-CSRF-Token': csrf } : {},
      body: JSON.stringify(body),
    })
    if (!response.ok) {
      const error = await response.json().catch(() => null)
      throw new ApiError(response.status, [error?.code, error?.traceId, JSON.stringify(error?.issues)].join(' '))
    }
    csrf = response.headers.get('X-CSRF-Token') || csrf
    const data: T = await response.json()
    if (draft || /^\/[^/]+\/targets\/[^/]+\/instances\/[^/]+$/.test(path)) {
      const version = draft ? (data as Draft).draftVersion : (data as Snapshot).baseline
      if (!version || response.headers.get('ETag') !== '"' + version + '"') throw new Error(t('api.etag'))
    }
    // Acceptance alone never proves the runtime has switched versions.
    if (response.status === 202 && (data as Job).status === 'ACTIVE') {
      return { ...data, status: 'QUEUED' }
    }
    return data
  }

  async function openInstance(scope: string, target: string, instance: string, route: string | null) {
    const s = await request<Snapshot>(scope + '/targets/' + segment(target) + '/instances/' + segment(instance))
    if (s.targetId !== target || s.instanceId !== instance || !s.routeId || (route && s.routeId !== route)) {
      throw new Error(t('api.instanceMismatch'))
    }
    const flow = scope + '/flows/' + segment(s.flowId)
    let draft: Draft | undefined
    try {
      draft = await request<Draft>(flow + '/draft')
    } catch (e) {
      if (!(e instanceof ApiError && e.status === 404)) throw e
    }
    return { snapshot: s, flow, draft }
  }
  return { request, openInstance }
}
