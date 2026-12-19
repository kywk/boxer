import type { Host } from './hosts'

export function drafts(host: Host, store: Pick<Storage, 'getItem' | 'setItem'> | undefined = undefined) {
  const key = 'boxer:b1:' + host.id
  return {
    read() {
      if (!host.writable) return host.source
      return (store ?? localStorage).getItem(key) ?? host.source
    },
    save(source: string) {
      if (host.writable && host.source) (store ?? localStorage).setItem(key, source)
    },
  }
}
