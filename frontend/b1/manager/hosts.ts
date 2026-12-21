import sample from '../prototype/example.yaml?raw'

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
  { id: 'local', name: '本機專案', source: sample, writable: true },
  { id: 'sales/route-a/A', name: 'Manager A', source: sample, writable: true },
  { id: 'sales/route-b/B', name: 'Manager B', source: sample.replace('customer-overview', 'customer-summary'), writable: true },
  { id: 'sales/route-c/C', name: 'Manager C · 缺來源', writable: false },
  { id: 'sales/route-d/D', name: 'Manager D · 唯讀', source: sample, writable: false },
]
