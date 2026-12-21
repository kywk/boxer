import { readFileSync } from 'node:fs'
import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vite'

export default defineConfig({
  root: 'editor',
  base: './',
  publicDir: false,
  plugins: [vue(), {
    name: 'boxer-offline-engine',
    buildStart() {
      for (const fileName of ['engine/worker.js', 'engine/boxer.wasm']) {
        const source = readFileSync(new URL('../public/' + fileName, import.meta.url))
        this.emitFile({ type: 'asset', fileName, source })
      }
    },
  }],
})
