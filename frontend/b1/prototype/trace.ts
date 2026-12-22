import type { Graph } from './document'
import { t } from '../i18n/index.ts'

export function simulate(graph:Graph,pin:boolean,retry:boolean) {
  const calls=graph.nodes.filter(n=>n.type==='call')
  const end=new Map<string,number>()
  const rows:{node:string,label:string,start:number,duration:number,failed:boolean}[]=[]
  for (const n of graph.order) {
    const deps=graph.edges.filter(e=>e.to===n.id)
    if (deps.some(e=>!end.has(e.from))) continue
    let start=Math.max(0,...deps.map(e=>end.get(e.from)!))
    function event(label:string,duration:number,failed=false) {
      rows.push({node:n.id,label,start,duration,failed})
      start+=duration
    }
    if (n===calls[1]) {
      event('✕ 503 #1',60,true)
      if (!retry) continue
      event(t('trace.wait'),100)
      event('✓ 200 #2',80)
    } else if (pin && n===calls[0]) event(t('trace.pinned'),0)
    else if (n.type==='call') event('✓ 200',85)
    else event('✓ '+(n.status??n.type),n.type==='jq'?9:3)
    end.set(n.id,start)
  }
  return rows.sort((a,b)=>a.start-b.start)
}
