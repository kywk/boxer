import { isMap, isScalar, parseDocument, visit } from 'yaml'

export type Point = { x: number, y: number }
export type Step = {
  id: string, type: string, inputs?: Record<string, string | null>, dependsOn?: string[],
  service?: string, method?: string, path?: string, status?: number, jq?: string, outputMode?: string
}
export const library = {
  call: { service: '', method: 'GET', path: '/' },
  jq: { inputs: { input: null }, outputMode: 'single', jq: '.input' },
  response: { status: 200, inputs: { body: null } },
}
export type Kind = keyof typeof library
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
      return { issue: `第 ${pos?.line} 行，第 ${pos?.col} 欄 · ${error.message.split('\n')[0]}`, offset: error.pos[0] }
    }
    const data = doc.toJS({ maxAliasCount: 30 })
    const nodes: Step[] = data?.spec?.nodes
    if (!Array.isArray(nodes)) throw Error('需要 spec.nodes 陣列')
    const ids = new Set<string>()
    const problems: {id:string, field:string, message:string}[] = []
    const edges: {from:string, to:string, key:string, control:boolean}[] = []
    const positions = new Map<string,Point>()
    nodes.forEach((node,i) => {
      if (!node || typeof node.id !== 'string' || !validId(node.id) || ids.has(node.id) ||
        typeof node.type !== 'string') throw Error(`節點 #${i+1} 需要唯一合法 id 與 type`)
      ids.add(node.id)
      const p = data.editor?.positions?.[node.id]
      positions.set(node.id, Number.isFinite(p?.x) && Number.isFinite(p?.y) ? p :
        { x: 32 + i%3*280, y: 32 + Math.floor(i/3)*240 })
    })
    const path = (id:string) => [...base, nodes.findIndex(n => n.id === id)]
    const offset = (id:string, field='id') => doc.getIn([...path(id),field],true)?.range?.[0] ?? 0
    for (const n of nodes) {
      if (n.inputs!=null && (typeof n.inputs!=='object'||Array.isArray(n.inputs))) throw Error(n.id+' 的 inputs 需要鍵值對')
      if (n.dependsOn!=null && !Array.isArray(n.dependsOn)) throw Error(n.id+' 的 dependsOn 需要陣列')
      const problem = (field:string,message:string) => problems.push({id:n.id,field,message})
      if (n.type === 'call' && (!n.service || !n.method || !n.path)) problem('service','請填寫服務、方法與路徑')
      if (n.type === 'jq' && !n.jq?.trim()) problem('jq','缺少 jq')
      if (n.type === 'response' && !Object.hasOwn(n.inputs??{},'body')) problem('inputs','缺少 body')
      function link(key:string, ref:unknown, control=false) {
        const from = typeof ref === 'string' ? ref.split('.')[0] : ''
        if (!control && from === 'request') return
        if (!ids.has(from)) problem(control ? 'dependsOn':'inputs', key+' 來源未設定或不存在')
        else edges.push({from,to:n.id,key,control})
      }
      for (const [key,ref] of Object.entries(n.inputs ?? {})) link(key,ref)
      for (const id of n.dependsOn ?? []) link(id,id,true)
    }
    const levels = new Map<string,number>()
    const order: Step[] = []
    while (order.length < nodes.length) {
      const ready = nodes.filter(n => !levels.has(n.id) && edges.every(e => e.to !== n.id || levels.has(e.from)))
      if (!ready.length) {
        const id = nodes.find(n => !levels.has(n.id))!.id
        problems.push({id,field:'inputs',message:'循環相依'})
        break
      }
      for (const n of ready) {
        levels.set(n.id,Math.max(0,...edges.filter(e => e.to === n.id).map(e => levels.get(e.from)!+1)))
        order.push(n)
      }
    }
    if (!nodes.length) problems.push({id:'',field:'nodes',message:'請新增節點'})
    function edit(change:(copy:typeof doc)=>void) {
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
    function map(id:string,key:string,ref:string|null) {
      if (!ids.has(id) || !identifier.test(key) || key==='__proto__') throw Error('請輸入合法欄位名稱')
      if (ref==='') throw Error('請指定來源欄位')
      if (ref) {
        const [from,...parts] = ref.split('.')
        if ((!ids.has(from) && from !== 'request') || parts.some(p => !p || /\s/.test(p)))
          throw Error('來源不存在或欄位路徑無效')
        const seen = new Set([id])
        for (const node of seen) for (const e of edges) if (e.from === node) seen.add(e.to)
        if (seen.has(from)) throw Error('拒絕連線，將造成循環相依')
      }
      return inputs(id,new Map([[key,ref]]))
    }
    function add(kind:string,p:Point) {
      let i=1
      if (!validId(kind)) throw Error('節點類型必須是合法識別碼')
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
      const bottom = Math.max(0,...nodes.map(n=>positions.get(n.id)!.y+180+34*Object.keys(n.inputs??{}).length))
      const text = edit(copy=>{
        for (const {node,p} of items) {
          const id = names.get(node.id)!
          const clone = structuredClone(node)
          clone.id = id
          if (clone.dependsOn) clone.dependsOn = clone.dependsOn.map(dep=>names.get(dep)??dep)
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
      const lanes = new Map<number,number>()
      const points = new Map<string,Point>()
      const stride = Math.max(220,...nodes.map(n => 160+Object.keys(n.inputs ?? {}).length*34))
      for (const n of nodes) {
        const level = levels.get(n.id) ?? 0
        const lane = lanes.get(level) ?? 0
        lanes.set(level,lane+1)
        points.set(n.id,{x:32+280*(vertical?lane:level),y:32+stride*(vertical?level:lane)})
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
      if (!validId(next) || ids.has(next)) throw Error('新 ID 必須唯一，以字母或底線開頭')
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
            if (keys.at(-1) === 'jq') {
              warnings.push(label+' 保留原文，請確認')
              return
            }
            let updated = value
            if (keys.some(k => ['inputs','dependsOn','mapping','tests'].includes(k)) &&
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
      nodes,edges,positions,order,problems,semantics,offset,set,map,move,layout,add,paste,rename,
      remove:(id:string) => edit(copy => { copy.deleteIn(path(id)); if (copy.hasIn(position(id))) copy.deleteIn(position(id)) }),
      clear:(id:string) => inputs(id,new Map(edges.filter(e=>e.to===id && !e.control).map(e=>[e.key,null]))),
    }, issue:'',offset:0 }
  } catch (error) { return { issue:String(error),offset:0 } }
}
