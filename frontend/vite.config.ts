import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { fileURLToPath } from 'node:url'
export default defineConfig({ plugins: [vue()], base: './',
 // Prebundle lazy views in dev so their first use doesn't reload the entire window.
 optimizeDeps:{include:['react','react/jsx-runtime','react-dom/client','cmdk','react-day-picker','react-day-picker/locale']},
 server:{port:5173,strictPort:true}, build:{rollupOptions:{input:{main:fileURLToPath(new URL('./index.html',import.meta.url)),icons:fileURLToPath(new URL('./file-icons.html',import.meta.url))}}} })
