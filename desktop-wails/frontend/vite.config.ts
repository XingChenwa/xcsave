import {defineConfig} from "vite";
import react from "@vitejs/plugin-react";
import vue from "@vitejs/plugin-vue";
import wails from "@wailsio/runtime/plugins/vite";

export default defineConfig({
  // The Mac build uses the WebKit supplied by the OS.
  build: {target: ['es2020', 'safari16']},
  server: {
    host: "127.0.0.1",
    fs: {allow: ["../.."]},
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
  plugins: [vue(), react(), wails("./bindings")],
});
