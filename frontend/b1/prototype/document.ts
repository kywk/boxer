import { isMap, isNode, isScalar, parseDocument, visit } from 'yaml'
import { t } from '../i18n/index.ts'

export type Point = { x: number, y: number }
export type Step = {
  id: string, type: string, inputs?: Record<string, string | null>, dependsOn?: string[],
  service?: string, method?: string, path?: string, status?: number, jq?: string, outputMode?: string
  after?: string[], then?: string, else?: string, cases?: Record<string,string>,
  branches?: string[], mode?: string, key?: string
}
export const library = {
  call: { service: '', method: 'GET', path: '/' },
  jq: { inputs: { input: null }, outputMode: 'single', jq: '.input' },
  branch: { inputs: { value: null }, jq: '.value == true', then: '', else: '' },
  switch: { inputs: { value: null }, jq: '.value', cases: {}, else: '' },
  merge: { mode: 'named', inputs: {} },
  response: { status: 200, inputs: { body: null } },
}
export type Kind = keyof typeof library
export const names: Record<Kind,string> = {call:'HTTP',jq:'jq',branch:'If / Else',switch:'Switch',merge:'Merge',response:'response'}
export function targets(n:Step): {label:string,ref?:string,path:(string|number)[]}[] {
  if(n.type==='branch') return [{label:'True',ref:n.then,path:['then']},{label:'False',ref:n.else,path:['else']}]
  if(n.type==='switch') return [
    ...Object.entries(n.cases??{}).map(([key,ref])=>({label:'Case '+key,ref,path:['cases',key]})),
    {label:'Default',ref:n.else,path:['else']},
  ]
  if(n.type==='merge') return (n.branches??[]).map((ref,i)=>({label:'#'+(i+1),ref,path:['branches',i]}))
  return []
}
export const rows = (n:Step) => Object.keys(n.inputs??{}).length+targets(n).length
export const output = (node: Step) => node.id + (node.type === 'call' ? '.body' : '')
const identifier = /^[a-zA-Z_][\w-]*$/
const validId = (id: string) => identifier.test(id) && !['request','__proto__','constructor','prototype'].includes(id)
const base = ['spec','nodes']
const position = (id: string) => ['editor','positions',id]
export type Graph = NonNullable<ReturnType<typeof inspect>['graph']>

export function inspect(source: string, arrangeMissing = false) {
  try {
    const doc = parseDocument(source)
    const error = doc.errors[0]
    if (error) {
      const pos = error.linePos?.[0]
      return { issue: t('doc.yamlPos', {line:pos?.line ?? '?', col:pos?.col ?? '?', message:error.message.split('\n')[0]!}), offset: error.pos[0] }
    }
    const data = doc.toJS({ maxAliasCount: 30 })
    const nodes: Step[] = data?.spec?.nodes
    if (!Array.isArray(nodes)) throw Error(t('doc.needNodes'))
    const ids = new Set<string>()
    const problems: {id:string, field:string, message:string}[] = []
    const edges: {from:string, to:string, key:string, control:boolean, target?:number}[] = []
    const positions = new Map<string,Point>()
    nodes.forEach((node,i) => {
      if (!node || typeof node.id !== 'string' || !validId(node.id) || ids.has(node.id) ||
        typeof node.type !== 'string') throw Error(t('doc.nodeId',{index:i+1}))
      ids.add(node.id)
      const p = data.editor?.positions?.[node.id]
      positions.set(node.id, Number.isFinite(p?.x) && Number.isFinite(p?.y) ? p :
        { x: 32 + i%3*280, y: 32 + Math.floor(i/3)*240 })
    })
    const path = (id:string) => [...base, nodes.findIndex(n => n.id === id)]
    const offset = (id:string, field='id') => {
      const node = doc.getIn([...path(id),field],true)
      return isNode(node) ? node.range?.[0] ?? 0 : 0
    }
    for (const n of nodes) {
      if (n.inputs!=null && (typeof n.inputs!=='object'||Array.isArray(n.inputs))) throw Error(t('doc.inputsMap',{id:n.id}))
      if (n.dependsOn!=null && !Array.isArray(n.dependsOn)) throw Error(t('doc.dependsOnArray',{id:n.id}))
      const problem = (field:string,message:string) => problems.push({id:n.id,field,message})
      if (n.type === 'call' && (!n.service || !n.method || !n.path)) problem('service',t('doc.callFields'))
      if (['jq','branch','switch'].includes(n.type) && !n.jq?.trim()) problem('jq',t('doc.missingJq'))
      if(n.type==='switch' && (!n.cases || typeof n.cases!=='object' || Array.isArray(n.cases) || !Object.keys(n.cases).length))
        problem('cases',t('doc.needCase'))
      if(n.type==='merge'){
        if(!['named','object','array','byKey'].includes(n.mode??'')) problem('mode',t('doc.mergeMode'))
        if(n.mode==='named' ? !Object.keys(n.inputs??{}).length || n.branches : !n.branches?.length || Object.keys(n.inputs??{}).length)
          problem('mode',t('doc.mergeSources'))
        if(n.mode==='byKey'&&!n.key) problem('key',t('doc.mergeKey'))
      }
      if (n.type === 'response' && !Object.hasOwn(n.inputs??{},'body')) problem('inputs',t('doc.missingBody'))
      function link(key:string, ref:unknown, control=false, target?:number) {
        const from = typeof ref === 'string' ? ref.split('.')[0] : ''
        if ((!control || target!==undefined) && (from === 'request'||from==='service_response')) return
        if (!ids.has(from)) problem(target!==undefined ? String(targets(n)[target].path[0]) : control ? 'after':'inputs', t('doc.sourceMissing',{key}))
        else edges.push({from,to:n.id,key,control,target})
      }
      for (const [key,ref] of Object.entries(n.inputs ?? {})) link(key,ref)
      for (const id of n.dependsOn ?? []) link(id,id,true)
      for (const id of n.after ?? []) link(id,id,true)
      targets(n).forEach(({label,ref},i)=>link(label,ref,n.type!=='merge',i))
    }
    const levels = new Map<string,number>()
    const order: Step[] = []
    while (order.length < nodes.length) {
      const ready = nodes.filter(n => !levels.has(n.id) && edges.every(e => e.to !== n.id || levels.has(e.from)))
      if (!ready.length) {
        const id = nodes.find(n => !levels.has(n.id))!.id
        problems.push({id,field:'inputs',message:t('doc.cycle')})
        break
      }
      for (const n of ready) {
        levels.set(n.id,Math.max(0,...edges.filter(e => e.to === n.id).map(e => levels.get(e.from)!+1)))
        order.push(n)
      }
    }
    if (!nodes.length) problems.push({id:'',field:'nodes',message:t('doc.addNode')})
    function edit(change:(copy:ReturnType<typeof doc.clone>)=>void) {
      const copy = doc.clone()
      change(copy)
      return copy.toString({lineWidth:0})
    }
    function set(id:string,key:string,value:unknown) {
      return edit(copy => copy.setIn([...path(id),key],typeof value==='object' ? copy.createNode(value) : value))
    }
    // Preserve surrounding formatting for scalar port edits, including inline comments.
    function inputs(id:string,updates:Map<string,string|null>) {
      const patches = []
      for (const [key,ref] of updates) {
        const scalar = doc.getIn([...path(id),'inputs',key],true)
        if (!isScalar(scalar) || !scalar.range || scalar.range[0]===scalar.range[1]) {
          return edit(copy=>{
            for (const [name,value] of updates) copy.setIn([...path(id),'inputs',name],value)
          })
        }
        const [start,end] = scalar.range
        const text = ref===null ? 'null' : /^[a-zA-Z_][\w.-]*$/.test(ref) && !/^(true|false|null)$/i.test(ref)
          ? ref : JSON.stringify(ref)
        patches.push({start,end,text})
      }
      return patches.sort((a,b)=>b.start-a.start).reduce((s,p)=>s.slice(0,p.start)+p.text+s.slice(p.end),source)
    }
    function validateRef(id:string,ref:string|null) {
      if (ref) {
        const [from,...parts] = ref.split('.')
        if ((!ids.has(from) && from !== 'request' && from !== 'service_response') || parts.some(p => !p || /\s/.test(p)))
          throw Error(t('doc.invalidRef'))
        const seen = new Set([id])
        for (const node of seen) for (const e of edges) if (e.from === node) seen.add(e.to)
        if (seen.has(from)) throw Error(t('doc.cycleRejected'))
      }
    }
    function map(id:string,key:string,ref:string|null) {
      if (!ids.has(id) || !identifier.test(key) || key==='__proto__') throw Error(t('doc.invalidField'))
      if (ref==='') throw Error(t('doc.needSource'))
      validateRef(id,ref)
      return inputs(id,new Map([[key,ref]]))
    }
    function connectTarget(id:string,index:number,ref:string) {
      const target = targets(nodes.find(n=>n.id===id)!)[index]
      validateRef(id,ref)
      return edit(copy=>copy.setIn([...path(id),...target.path],ref))
    }
    function mergeMode(n:Step, mode:string) {
      return edit(copy=>{
        const p=path(n.id)
        copy.setIn([...p,'mode'],mode)
        if(mode!=='byKey') copy.deleteIn([...p,'key'])
        if(mode==='named'){
          const values = Object.fromEntries((n.branches??[]).map((ref,i)=>['item'+(i+1),ref]))
          copy.deleteIn([...p,'branches'])
          copy.setIn([...p,'inputs'],copy.createNode(values))
        } else if(n.mode==='named'){
          copy.deleteIn([...p,'inputs'])
          copy.setIn([...p,'branches'],copy.createNode(Object.values(n.inputs??{})))
        }
      })
    }
    function add(kind:string,p:Point) {
      let i=1
      if (!validId(kind)) throw Error(t('doc.invalidKind'))
      while (ids.has(kind+i)) i++
      const id = kind+i
      const text = edit(copy => {
        copy.addIn(base,copy.createNode({id,type:kind,...library[kind as Kind]}))
        copy.setIn(position(id),copy.createNode(p))
      })
      return {id,text}
    }
    function paste(items:{node:Step,p:Point}[]) {
      const names = new Map<string,string>()
      for (const {node} of items) {
        let i=1
        while (ids.has(node.id+'_copy'+i)) i++
        names.set(node.id,node.id+'_copy'+i)
      }
      const top = Math.min(...items.map(item=>item.p.y))
      const bottom = Math.max(0,...nodes.map(n=>positions.get(n.id)!.y+180+34*rows(n)))
      const text = edit(copy=>{
        for (const {node,p} of items) {
          const id = names.get(node.id)!
          const clone = structuredClone(node)
          clone.id = id
          if (clone.dependsOn) clone.dependsOn = clone.dependsOn.map(dep=>names.get(dep)??dep)
          if (clone.after) clone.after = clone.after.map(dep=>names.get(dep)??dep)
          const remap=(ref:string)=>{
            if(typeof ref!=='string') return ref
            const from=ref.split('.')[0]
            return (names.get(from)??from)+ref.slice(from.length)
          }
          if(clone.then) clone.then=remap(clone.then)
          if(clone.else) clone.else=remap(clone.else)
          if(clone.cases) clone.cases=Object.fromEntries(Object.entries(clone.cases).map(([key,ref])=>[key,remap(ref)]))
          if(clone.branches) clone.branches=clone.branches.map(remap)
          for (const [key,ref] of Object.entries(clone.inputs??{})) {
            if (!ref || typeof ref!=='string') continue
            const from = ref.split('.')[0]
            if (names.has(from)) clone.inputs![key]=names.get(from)+ref.slice(from.length)
          }
          copy.addIn(base,copy.createNode(clone))
          copy.setIn(position(id),copy.createNode({x:p.x,y:p.y-top+bottom}))
        }
      })
      return {text,ids:[...names.values()]}
    }
    function move(points:Map<string,Point>) {
      return edit(copy => {
        for (const [id,p] of points) for (const key of ['x','y']) copy.setIn([...position(id),key],p[key as keyof Point])
      })
    }
    function arranged(vertical:boolean) {
      // Keep a short branch beside the longer branch it joins. Otherwise
      // its wire can run behind a switch in an intermediate column.
      const columns = new Map(levels)
      for (const n of [...order].reverse()) {
        const next = edges.filter(e=>e.from===n.id).map(e=>columns.get(e.to))
        if (next.length && next.every((v): v is number => v !== undefined))
          columns.set(n.id,Math.min(...next)-1)
      }
      const lanes = new Map<number,number>()
      const points = new Map<string,Point>()
      const stride = Math.max(220,...nodes.map(n => 160+rows(n)*34))
      for (const n of nodes) {
        const level = columns.get(n.id) ?? 0
        const lane = lanes.get(level) ?? 0
        lanes.set(level,lane+(vertical ? 1 : 160+rows(n)*34))
        points.set(n.id,{x:32+280*(vertical?lane:level),y:32+(vertical?stride*level:lane)})
      }
      if (!vertical) {
        const height = Math.max(0,...lanes.values())
        for (const [id,p] of points) p.y += Math.floor((height-lanes.get(columns.get(id)??0)!)/2)
      }
      return points
    }
    const layout = (vertical:boolean) => move(arranged(vertical))
    // Manager snapshots lack editor metadata. Keep computed positions out of YAML.
    if (arrangeMissing) {
      for (const [id,point] of arranged(false)) {
        const saved = data.editor?.positions?.[id]
        if (!Number.isFinite(saved?.x) || !Number.isFinite(saved?.y)) positions.set(id,point)
      }
    }
    function rename(id:string,next:string) {
      if (!validId(next) || ids.has(next)) throw Error(t('doc.renameInvalid'))
      const changes:string[] = []
      const warnings:string[] = []
      const text = edit(copy => {
        copy.setIn([...path(id),'id'],next)
        const positions = copy.getIn(['editor','positions'],true)
        if (isMap(positions)) for (const pair of positions.items)
          if (isScalar(pair.key) && pair.key.value === id) pair.key.value = next
        visit(copy,{
          Scalar(key,node,parents) {
            if (key === 'key' || typeof node.value !== 'string') return
            const keys = parents.flatMap(p => 'key' in p && isScalar(p.key) ? [String(p.key.value)] : [])
            const value = node.value
            if (!value.includes(id)) return
            const line = source.slice(0,node.range?.[0]).split('\n').length
            const label = keys.join('.')+' · L'+line
            if (keys.at(-1) === 'jq' && keys.at(-2)!=='cases') {
              warnings.push(t('doc.renameKeep',{label}))
              return
            }
            let updated = value
            if (keys.some(k => ['inputs','dependsOn','after','then','else','cases','branches','mapping','tests'].includes(k)) &&
              (value === id || value.startsWith(id+'.'))) updated = next+value.slice(id.length)
            updated = updated.replace(new RegExp('(\\{\\{\\s*)'+id+'(?=\\.|\\s*\\}\\})','g'),'$1'+next)
            if (updated !== value) {
              changes.push(label+' → '+updated)
              node.value = updated
            }
          }
        })
      })
      return {text,changes,warnings}
    }
    const endpoint = data.spec.endpoint
    const semantics = JSON.stringify(data.spec)
    return { graph: {name:data.metadata?.name ?? 'Untitled',path:endpoint?.path,method:endpoint?.method,
      nodes,edges,positions,order,problems,semantics,offset,set,map,move,layout,add,paste,rename,connectTarget,mergeMode,
      remove:(id:string) => edit(copy => { copy.deleteIn(path(id)); if (copy.hasIn(position(id))) copy.deleteIn(position(id)) }),
      clear:(id:string) => inputs(id,new Map(edges.filter(e=>e.to===id && !e.control && e.target===undefined).map(e=>[e.key,null]))),
    }, issue:'',offset:0 }
  } catch (error) { return { issue:String(error),offset:0 } }
}
