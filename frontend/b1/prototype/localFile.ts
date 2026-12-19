import { inspect } from './document.ts'

const maxYamlMiB = 1
const extension = /\.ya?ml$/i

export async function readYaml(file: File) {
  if (!extension.test(file.name)) throw Error('請選擇 .yaml 或 .yml 檔案')
  if (file.size > maxYamlMiB * 1024 * 1024) throw Error(`檔案超過匯入上限 ${maxYamlMiB} MiB`)
  const text = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
  if (!text.trim()) throw Error('檔案沒有內容')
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
