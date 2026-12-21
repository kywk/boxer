import { computed, onScopeDispose, shallowRef, watch } from 'vue'
import { drafts } from '../manager/drafts.ts'
import type { Host } from '../manager/hosts.ts'
import { inspect } from './document.ts'
import { fileDraft, readYaml, restoreFile } from './localFile.ts'
import { useHistory } from './useHistory.ts'

export function useFileDraft(host: Host) {
  const storage = drafts(host)
  const saved = shallowRef('本機草稿')
  const local = host.id === 'local'
  const filename = shallowRef('composition.yaml')
  const initial = shallowRef(host.source!)
  const baseline = shallowRef<string>()
  try {
    const raw = storage.read() ?? host.source!
    if (local) {
      const file = restoreFile(raw, host.source!)
      filename.value = file.name
      initial.value = file.text
      if (!file.dirty) baseline.value = file.text
    } else initial.value = raw
  } catch { saved.value = '讀取失敗' }
  const { source, selected, history, future, record, travel } = useHistory(initial.value)
  const dirty = computed(() => local && source.value !== baseline.value)
  const saveFailed = shallowRef(false)
  const atRisk = computed(() => local && (dirty.value || saveFailed.value))
  function canLeave() {
    return !atRisk.value || window.confirm('目前的變更尚未匯出或草稿儲存失敗。確定要繼續嗎？')
  }
  function beforeUnload(event: BeforeUnloadEvent) {
    event.preventDefault()
    event.returnValue = true
  }
  watch(atRisk, active => {
    if (active) window.addEventListener('beforeunload', beforeUnload)
    else window.removeEventListener('beforeunload', beforeUnload)
  }, { immediate: true })
  const fileVersion = shallowRef(0)
  let request = 0
  onScopeDispose(() => {
    request++
    window.removeEventListener('beforeunload', beforeUnload)
  })
  const valid = shallowRef(host.source!)
  const current = computed(() => inspect(source.value, !!host.session))
  const graph = computed(() => current.value.graph ?? inspect(valid.value, !!host.session).graph ?? inspect('spec: {nodes: []}').graph!)
  const locked = computed(() => !host.writable || !!current.value.issue)
  const blocked = computed(() => !!current.value.issue || graph.value.problems.length > 0)
  const note = shallowRef('')
  if (current.value.graph) valid.value = initial.value

  function change(text:string,id=selected.value,raw=false) {
    if (host.writable && (raw || !locked.value)) record(text,id)
  }
  function cancel() {
    if (canLeave()) change(initial.value,undefined,true)
  }
  function save() {
    try {
      storage.save(local ? fileDraft(filename.value, source.value, dirty.value) : source.value)
      saved.value = '已存本機'
      saveFailed.value = false
    } catch {
      saved.value = '儲存失敗，請重試'
      saveFailed.value = true
    }
  }
  watch(source, () => {
    if (current.value.graph) valid.value = source.value
    note.value = ''
    save()
  })

  async function importFile(file: File) {
    if (!local || !host.writable) return
    const token = ++request
    try {
      const { text } = await readYaml(file)
      if (token !== request || !canLeave()) return
      filename.value = file.name
      initial.value = baseline.value = text
      history.value = []
      future.value = []
      note.value = ''
      if (source.value === text) save()
      else source.value = text
      fileVersion.value++
    } catch (error) {
      if (token === request) note.value = '匯入失敗，請確認為 UTF-8 Boxer YAML。' + String(error)
    }
  }
  function download() {
    const a=document.createElement('a')
    a.href=URL.createObjectURL(new Blob([source.value],{type:'application/yaml'}))
    a.download=filename.value
    a.click()
    if (local) {
      baseline.value = source.value
      save()
    }
    setTimeout(()=>URL.revokeObjectURL(a.href),1000)
  }

  return {
    local, filename, fileVersion, initial, dirty, saved, saveFailed, note,
    source, selected, history, future, travel, current, graph, valid, locked, blocked,
    change, cancel, save, canLeave, importFile, download,
  }
}
