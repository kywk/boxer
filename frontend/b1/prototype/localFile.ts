import { parse } from 'yaml'
import { inspect } from './document.ts'

const maxYamlMiB = 1
const extension = /\.ya?ml$/i

async function readText(file: File) {
  if (!extension.test(file.name)) throw Error('請選擇 .yaml 或 .yml 檔案')
  if (file.size > maxYamlMiB * 1024 * 1024) throw Error(`檔案超過匯入上限 ${maxYamlMiB} MiB`)
  const text = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
  if (!text.trim()) throw Error('檔案沒有內容')
  return text
}

export function downloadYaml(name: string, text: string) {
  const link = document.createElement('a')
  link.href = URL.createObjectURL(new Blob([text], { type: 'application/yaml' }))
  link.download = name
  link.click()
  setTimeout(() => URL.revokeObjectURL(link.href), 1000)
}

export async function readYaml(file: File) {
  const text = await readText(file)
  const result = inspect(text)
  if (!result.graph) throw Error(result.issue)
  return { text, graph: result.graph }
}

export function restoreFile(raw: string, sample: string) {
  // 舊版草稿只存 YAML 原文，無法確認是否匯出過。
  if (raw.startsWith('{"boxerDraft":1,')) {
    const { name, text, dirty } = JSON.parse(raw)
    if (typeof name === 'string' && extension.test(name) && typeof text === 'string' && typeof dirty === 'boolean')
      return { name, text, dirty }
    throw Error('草稿格式錯誤')
  }
  return { name: 'composition.yaml', text: raw, dirty: raw !== sample }
}

export function fileDraft(name: string, text: string, dirty: boolean) {
  return JSON.stringify({ boxerDraft: 1, name, text, dirty })
}

export async function readLabFile(file: File, kind: 'Environment' | 'TestSuite') {
  const text = await readText(file)
  const doc = parse(text, { maxAliasCount: 30 })
  if (doc?.apiVersion !== 'boxer/v1' || doc.kind !== kind) throw Error('需要 boxer/v1 ' + kind)
  const first = doc.spec?.cases?.[0]?.name
  return { text, firstCase: typeof first === 'string' ? first : '' }
}
