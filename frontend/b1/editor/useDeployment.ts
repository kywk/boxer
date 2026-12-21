import { computed, shallowRef } from 'vue'
import { ApiError, segment, type Job, type Snapshot, type management } from './management'

type Submission = { path: string; body: object; key: string; expectedId?: string }

export function useDeployment(request: ReturnType<typeof management>['request'], scope: string) {
  const job = shallowRef<Job>()
  const pending = shallowRef<Submission>()
  const locked = computed(() => !!pending.value || !!job.value && !['ACTIVE', 'FAILED'].includes(job.value.status))

  function check(data: Job, instance: Snapshot, expectedId?: string) {
    if ('exportOnly' in data || !data.deploymentId || !data.status || (expectedId && data.deploymentId !== expectedId)
      || (data.flowId && data.flowId !== instance.flowId)
      || (data.targetId && data.targetId !== instance.targetId)
      || (data.instanceId && data.instanceId !== instance.instanceId)) {
      throw new Error('部署資料與目前實例不符')
    }
    job.value = data
  }

  async function refresh(instance: Snapshot, id: string) {
    check(await request<Job>(scope + '/deployments/' + segment(id)), instance, id)
  }

  async function submit(instance: Snapshot, operation: Submission) {
    pending.value = operation
    try {
      const result = await request<Job>(operation.path, operation.body, { 'Idempotency-Key': operation.key })
      check(result, instance, operation.expectedId)
      pending.value = undefined
    } catch (error) {
      // A lost response may hide an accepted operation. Retry only the exact same request.
      if (error instanceof ApiError && error.status < 500 && ![408, 429].includes(error.status)) {
        pending.value = undefined
      }
      throw error
    }
  }

  function publish(instance: Snapshot, previewId: string, reason: string) {
    return submit(instance, {
      path: scope + '/flows/' + segment(instance.flowId) + '/deployments',
      body: { previewId, reason }, key: crypto.randomUUID(),
    })
  }

  function reconcile(instance: Snapshot, id: string, reason: string) {
    return submit(instance, {
      path: scope + '/deployments/' + segment(id) + '/reconcile',
      body: { reason }, key: crypto.randomUUID(), expectedId: id,
    })
  }

  return { job, pending, locked, refresh, publish, reconcile, submit }
}
