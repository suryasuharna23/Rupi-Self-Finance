import { createHash } from 'node:crypto'
import { readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig, type Plugin } from 'vite'

const outDir = path.resolve(import.meta.dirname, '../internal/web/static')

function files(dir: string, base = dir): string[] {
  return readdirSync(dir).flatMap((name) => {
    const full = path.join(dir, name)
    return statSync(full).isDirectory() ? files(full, base) : ['/' + path.relative(base, full)]
  })
}

// Lists the built files in sw.js so the app opens offline, and names the cache
// after their contents so a new build replaces the old one.
function offlineShell(): Plugin {
  return {
    name: 'rupi-offline-shell',
    apply: 'build',
    closeBundle() {
      const shell = files(outDir)
        // Other alphabets of the font load from the network if a page ever needs them.
        .filter(
          (f) => f !== '/sw.js' && !f.endsWith('.map') && !/geist-(?!latin-wght)/.test(f) && !/fraunces-(?!latin-opsz)/.test(f),
        )
        .map((f) => (f === '/index.html' ? '/' : f))
        .sort()
      const hash = createHash('sha256')
      for (const f of shell) hash.update(readFileSync(path.join(outDir, f === '/' ? 'index.html' : f)))
      const sw = path.join(outDir, 'sw.js')
      writeFileSync(
        sw,
        readFileSync(sw, 'utf8')
          .replace('__BUILD__', hash.digest('hex').slice(0, 12))
          .replace('__SHELL__', JSON.stringify(shell)),
      )
    },
  }
}

export default defineConfig({
  plugins: [react(), tailwindcss(), offlineShell()],
  resolve: { alias: { '@': path.resolve(import.meta.dirname, './src') } },
  // The Go program embeds this folder, so a plain "go build" needs no Node.
  build: { outDir, emptyOutDir: true },
  // npm run dev: the app on :5173, the API from a local "make run".
  server: { proxy: { '/api': 'http://localhost:8080' } },
})
