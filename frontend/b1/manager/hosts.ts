import sample from '../prototype/example.yaml?raw'
import { t } from '../i18n/index.ts'

export interface Host {
  id: string
  name: string
  directory?: string
  source?: string
  writable: boolean
  session?: { text: string, update: (text: string) => void }
  theme?: 'light' | 'dark'
}

export const hosts: Host[] = [
  { id: 'local', get name() { return t('host.local') }, source: sample, writable: true },
  { id: 'sales/route-a/A', name: 'Manager A', source: sample, writable: true },
  { id: 'sales/route-b/B', name: 'Manager B', source: sample.replace('customer-overview', 'customer-summary'), writable: true },
  { id: 'sales/route-c/C', get name() { return t('host.missingSource') }, writable: false },
  { id: 'sales/route-d/D', get name() { return t('host.readOnly') }, source: sample, writable: false },
]
