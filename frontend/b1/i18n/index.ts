import { shallowRef, watchEffect } from 'vue'
import en from './en.ts'
import zhTW from './zh-TW.ts'
import zhCN from './zh-CN.ts'
import type { Catalog, MessageKey } from './types.ts'

export type { MessageKey }
export const locales = [
  { id: 'en', name: 'English', lang: 'en' },
  { id: 'zh-TW', name: '繁體中文', lang: 'zh-Hant-TW' },
  { id: 'zh-CN', name: '简体中文', lang: 'zh-Hans-CN' },
] as const
export type Locale = typeof locales[number]['id']
export const catalogs: Record<Locale, Catalog> = { en, 'zh-TW': zhTW, 'zh-CN': zhCN }

const storageKey = 'boxer:locale'

/** Maps BCP 47 tags in preference order to a supported locale. Unknown tags fall back to English. */
export function resolveLocale(tags: readonly (string | null | undefined)[]): Locale {
  for (const raw of tags) {
    const tag = raw?.trim().toLowerCase()
    if (!tag) continue
    if (tag === 'en' || tag.startsWith('en-')) return 'en'
    if (tag === 'zh' || tag.startsWith('zh-')) {
      if (/^zh-hans\b/.test(tag)) return 'zh-CN'
      return /^zh-(hant|tw|hk|mo)\b/.test(tag) ? 'zh-TW' : 'zh-CN'
    }
  }
  return 'en'
}

function stored() {
  try { return globalThis.localStorage?.getItem(storageKey) } catch { return null }
}

function detect(): Locale {
  const query = globalThis.location ? new URLSearchParams(globalThis.location.search).get('lang') : null
  return resolveLocale([query, stored(), ...(globalThis.navigator?.languages ?? [])])
}

/** Reading this ref inside t() makes templates and computed values follow locale changes. */
export const locale = shallowRef<Locale>(detect())

export function setLocale(next: Locale) {
  if (!Object.hasOwn(catalogs, next)) return
  locale.value = next
  try { globalThis.localStorage?.setItem(storageKey, next) } catch { /* Storage may be blocked. */ }
}

export function t(key: MessageKey, params: Record<string, string | number> = {}) {
  const text = catalogs[locale.value][key] ?? en[key] ?? key
  return text.replace(/\{(\w+)\}/g, (match, name) => Object.hasOwn(params, name) ? String(params[name]) : match)
}

/** Keeps <html lang> and the tab title in step with the active locale. */
export function bindDocument(title: () => string) {
  watchEffect(() => {
    document.documentElement.lang = locales.find(l => l.id === locale.value)!.lang
    document.title = title()
  })
}
