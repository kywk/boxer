import { parseDocument } from 'yaml'

export type Pin = { name:string, id:string, samples:unknown[], context:string }

export function fixtures(text:string, name:string, pin?:Pin) {
  const doc = parseDocument(text)
  if (doc.errors.length) throw doc.errors[0]
  const cases = doc.toJS({maxAliasCount:50})?.spec?.cases
  if (!Array.isArray(cases)) throw Error('缺少 spec.cases')
  const index = cases.findIndex(c=>c?.name===name)
  if (index<0 || !name) throw Error('找不到指定案例')
  const mocks = cases[index].mocks
  if (pin) {
    if (pin.name!==name || !Array.isArray(mocks?.[pin.id])) throw Error('Pin 來源已變更，請解除 Pin')
    doc.setIn(['spec','cases',index,'mocks',pin.id],pin.samples)
    mocks[pin.id]=pin.samples
  }
  return { mocks, request:cases[index].request, text:pin ? doc.toString() : text }
}

export function sampleInputs(inputs:Record<string,string|null>, mocks:Record<string,unknown[]>, endpoint?:string, request?:string) {
  const parts = endpoint?.split('/') ?? []
  const values = request?.split('/') ?? []
  return Object.fromEntries(Object.entries(inputs).map(([key,path])=>{
    if (path?.startsWith('request.path.') && parts.length === values.length) {
      const i = parts.indexOf('{'+path.slice(13)+'}')
      if (i>=0) return [key,values[i]]
    }
    const match = path?.match(/^(.+)\.body$/)
    const first = match && mocks?.[match[1]]?.[0]
    if (!first || typeof first!=='object' || !('body' in first)) throw Error('請手動輸入 '+key+'，無法從首筆 Mock 取得 '+path)
    return [key,first.body]
  }))
}
