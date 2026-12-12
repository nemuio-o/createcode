import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
export default defineConfig({
  plugins: [react()],
  server: {
    host: "127.0.0.1",
    port: Number(process.env.CC_VITE_PORT || 5173),
    strictPort: true,
    proxy: {
      "/desktop-api": {
        target: `http://127.0.0.1:${process.env.CC_BRIDGE_PORT || 9147}`,
        changeOrigin: true,
        configure(proxy, { target }) {
          proxy.on("proxyReq", (request) => request.setHeader("origin", target));
        },
      },
    },
  },
  build: { outDir: "dist" },
});
