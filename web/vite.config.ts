import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// The Go binary embeds dist/ and serves it at /, next to /v1. In development
// Vite serves the interface and forwards the API to `radar serve`.
export default defineConfig({
  plugins: [react()],
  build: {
    outDir: "dist",
    emptyOutDir: true,
  },
  server: {
    proxy: {
      "/v1": "http://localhost:8080",
    },
  },
});
