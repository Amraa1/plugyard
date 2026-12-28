import { readFileSync } from "node:fs"
import { resolve } from "node:path"
import tailwindcss from "@tailwindcss/vite"
import { defineConfig } from "vite"

export default defineConfig({
  resolve: { alias: { "@": resolve(import.meta.dirname, "src") } },
  plugins: [
    tailwindcss(),
    {
      name: "font-licenses",
      generateBundle() {
        for (const font of ["geist", "geist-mono"]) {
          this.emitFile({
            type: "asset",
            fileName: "assets/" + font + "-license.txt",
            source: readFileSync("node_modules/@fontsource-variable/" + font + "/LICENSE"),
          })
        }
      },
    },
  ],
  build: {
    outDir: "../internal/webui/static",
    emptyOutDir: true,
    license: { fileName: "licenses.txt" },
  },
})
