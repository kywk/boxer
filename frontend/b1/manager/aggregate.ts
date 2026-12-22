import { isAlias, isPair, isScalar, parseDocument, stringify, visit } from 'yaml'
import { aggregate, canonical, checkNodes } from '../../manager-integration/protocol.js'
import { validateGraph } from '../../manager-integration/graph.js'
import { t } from '../i18n/index.ts'

const same = (a: unknown,b: unknown) => canonical(a) === canonical(b)

function decode(text: string) {
  const doc = parseDocument(text)
  if (doc.errors.length || doc.warnings.length) throw Error(t('aggregate.parse'))
  visit(doc, (_, node) => {
    if (isAlias(node) || (isPair(node) ? !isScalar(node.key) || typeof node.key.value !== 'string' : node?.tag)) throw Error(t('aggregate.unsupported'))
  })
  return doc.toJS({maxAliasCount:0})
}

// Service URLs belong to the environment, never to the Composition.
export function composition(snapshot: any) {
  const { route, routeId } = snapshot
  const config = aggregate(snapshot.config)
  if (!routeId || route.id !== routeId) throw Error(t('aggregate.route'))
  validateGraph(config,route)
  const {services, path, method, ...spec} = config
  const source = stringify({
    apiVersion:'boxer/v1', kind:'Composition', metadata:{name:route.name},
    spec:{endpoint:{method:route.methods[0],path}, ...spec},
  }, {lineWidth:0, defaultStringType:'QUOTE_DOUBLE', defaultKeyType:'PLAIN'})
  const doc = decode(source)
  const {endpoint, ...rest} = doc.spec
  const restored = {...rest, services, path:endpoint.path, ...(method === undefined ? {} : {method:endpoint.method})}
  if (doc.metadata.name !== route.name || endpoint.method !== route.methods[0] || !same(restored,config))
    throw Error(t('aggregate.mismatch'))
  return source
}

export function changes(source: string, draft: string, snapshot?: any) {
  const base = decode(source)
  const next = decode(draft)
  delete next.editor
  const diff = checkNodes(next.spec.nodes,base.spec.nodes,snapshot?.flowEditing)
  if (snapshot?.flowEditing) validateGraph({...aggregate(snapshot.config), nodes:next.spec.nodes},snapshot.route)
  base.spec.nodes = next.spec.nodes
  if (!same(base,next)) throw Error(t('aggregate.nodesOnly'))
  return {nodes:next.spec.nodes, diff, draft}
}
