import { parse, stringify } from 'yaml'
import { aggregate, canonical, checkNodes } from '../../manager-integration/protocol.js'

const same = (a: unknown,b: unknown) => canonical(a) === canonical(b)

// B2 has no original Composition document. Reconstruct only the reviewed
// template, then verify every config field after a YAML round trip.
export function composition(snapshot: any, template: any) {
  const { route, routeId } = snapshot
  const config = aggregate(snapshot.config)
  if (route.id !== routeId || !route.name || typeof route.name !== 'string' ||
      !same(route.methods,template.methods) || !same(route.paths,template.paths) ||
      route.strip_path !== false) throw Error('無法核對 Route')
  const expected = structuredClone(template.plugins[0].config)
  for (const key of Object.keys(expected.services)) {
    const value = config.services[key]
    if (typeof value !== 'string' || !/^https:\/\/[\w.-]+(:\d+)?$|^http:\/\/127\.0\.0\.1(:\d+)?$/.test(value))
      throw Error('無法核對服務')
    expected.services[key] = value
  }
  checkNodes(config.nodes, expected.nodes)
  expected.nodes = config.nodes
  if (!same(config, expected)) throw Error('設定含不支援的欄位')
  const source = stringify({
    apiVersion:'boxer/v1', kind:'Composition', metadata:{name:route.name},
    spec:{endpoint:{method:route.methods[0], path:config.path}, mode:config.mode, nodes:config.nodes},
  }, {lineWidth:0})
  const doc = parse(source)
  const restored = {services:config.services, path:doc.spec.endpoint.path, mode:doc.spec.mode, nodes:doc.spec.nodes}
  if (doc.metadata.name !== route.name || doc.spec.endpoint.method !== route.methods[0] || !same(restored,config))
    throw Error('來源核對失敗')
  return source
}

export function changes(source: string, draft: string) {
  const base = parse(source)
  const next = parse(draft, {maxAliasCount:0})
  delete next.editor
  checkNodes(next.spec.nodes,base.spec.nodes)
  const diff = [2,3].flatMap(i => {
    const key = i === 2 ? 'jq' : 'status'
    const before = base.spec.nodes[i][key]
    const after = next.spec.nodes[i][key]
    return before === after ? [] : [{field:base.spec.nodes[i].id + '.' + key, before, after}]
  })
  base.spec.nodes = next.spec.nodes
  if (!same(base,next)) throw Error('無法回寫節點以外的變更')
  return {nodes:next.spec.nodes, diff}
}
