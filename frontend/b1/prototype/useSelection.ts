import { computed, shallowRef, watch, type ComputedRef, type Ref } from 'vue'
import type { Graph, Point, Step } from './document.ts'

export function useSelection(
  graph: ComputedRef<Graph>, selected: Ref<string>, locked: ComputedRef<boolean>,
  change: (text: string, id: string) => void,
) {
  const node = computed(()=>graph.value.nodes.find(n=>n.id===selected.value))
  const marks = shallowRef<string[]>([])
  const clipboard = shallowRef<{node:Step,p:Point}[]>([])
  function toggle(id:string) {
    marks.value=marks.value.includes(id)?marks.value.filter(key=>key!==id):[...marks.value,id]
  }
  function copyNodes() {
    const ids=marks.value.length?marks.value:[selected.value]
    clipboard.value=graph.value.nodes.filter(n=>ids.includes(n.id)).map(node=>({node,p:graph.value.positions.get(node.id)!}))
  }
  function pasteNodes() {
    if (locked.value || !clipboard.value.length) return
    const {text,ids}=graph.value.paste(clipboard.value)
    change(text,ids[0])
    marks.value=[]
    return ids[0]
  }
  function duplicate() {
    if (locked.value) return
    copyNodes()
    return pasteNodes()
  }

  function resetSelection() {
    marks.value = []
    clipboard.value = []
    selected.value = graph.value.nodes.find(n => n.type==='branch'||n.type==='switch')?.id
      ?? graph.value.nodes.find(n => n.type === 'jq')?.id ?? graph.value.nodes[0]?.id ?? ''
  }
  resetSelection()
  watch(graph, () => {
    marks.value = marks.value.filter(id => graph.value.positions.has(id))
    if (!node.value) selected.value = graph.value.nodes[0]?.id ?? ''
  })

  return {
    node, marks, clipboard, toggle, copyNodes, pasteNodes, duplicate, resetSelection,
  }
}
