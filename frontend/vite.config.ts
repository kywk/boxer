import { defineConfig, loadEnv } from 'vite'
import vue from '@vitejs/plugin-vue'
import { fileURLToPath } from 'url'

export default defineConfig({
  plugins: [vue()],
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  server: {
    proxy: {
      '/api/v1': 'http://127.0.0.1:' + (Number(loadEnv('development', '.', 'BOXER_LAB_PORT').BOXER_LAB_PORT) || 8081),
      '/api/codegen': 'http://localhost:8080',
    },
  },
})
