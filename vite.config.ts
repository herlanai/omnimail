import { defineConfig } from "vite"
import { tanstackStart } from "@tanstack/react-start/plugin/vite"
import react from "@vitejs/plugin-react"

export default defineConfig({
  plugins: [tanstackStart({ prerender: { enabled: true } }), react()],
  resolve: { tsconfigPaths: true },
  server: {
    host: "127.0.0.1",
    port: 5186,
    strictPort: true,
    watch: { ignored: ["**/build/**", "**/test-results/**", "**/dist/**"] },
    fs: { allow: ["."] },
    proxy: { "/omniweb/": { target: "http://127.0.0.1:7386", changeOrigin: true } },
  },
})
