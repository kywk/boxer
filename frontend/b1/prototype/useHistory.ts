import { shallowRef } from 'vue'

type Snapshot = { text: string, id: string }

export function useHistory(initial: string) {
  const source = shallowRef(initial)
  const selected = shallowRef('')
  const history = shallowRef<Snapshot[]>([])
  const future = shallowRef<Snapshot[]>([])
  const snapshot = () => ({ text: source.value, id: selected.value })

  function apply({text,id}: Snapshot) {
    source.value = text
    selected.value = id
  }

  function record(text: string, id = selected.value) {
    if (text === source.value) return
    history.value = [...history.value.slice(-99), snapshot()]
    future.value = []
    apply({text,id})
  }

  function travel(back: boolean) {
    const from = back ? history : future
    const to = back ? future : history
    const state = from.value.at(-1)
    if (!state) return
    to.value = [...to.value,snapshot()]
    from.value = from.value.slice(0,-1)
    apply(state)
  }

  return { source, selected, history, future, record, travel }
}
