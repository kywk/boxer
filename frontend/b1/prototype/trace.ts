import type { NodeId } from './document'

export function simulate(pin: boolean, retry: boolean) {
  function event(node: NodeId, label: string, start: number, duration: number, failed = false) {
    return { node, label, start, duration, failed }
  }
  return [
    event('customer', pin ? 'Pin · 0 次呼叫' : '✓ 200', 0, pin ? 0 : 85),
    event('policies', '✕ 503 #1', 0, 60, true),
    ...(retry ? [
      event('policies', '等待', 60, 100),
      event('policies', '✓ 200 #2', 160, 80),
      event('compose', '✓ jq', 240, 9),
      event('result', '✓ 200', 249, 3),
    ] : []),
  ]
}
