import { fileURLToPath } from "node:url"
import { defineConfig } from "vite"
import { tanstackStart } from "@tanstack/react-start/plugin/vite"
import react from "@vitejs/plugin-react"

const sdk = fileURLToPath(new URL("../omnigo/omniweb/client/index.ts", import.meta.url))
export default defineConfig({
  plugins: [tanstackStart({ prerender: { enabled: true } }), react()],
  resolve: { alias: { "@omnigo/client": sdk } },
  server: {
    host: "127.0.0.1",
    port: 5186,
    strictPort: true,
    watch: { ignored: ["**/build/**", "**/test-results/**", "**/dist/**"] },
    fs: { allow: [".", sdk] },
    proxy: { "/omniweb/": { target: "http://127.0.0.1:7386", changeOrigin: true } },
  },
})
