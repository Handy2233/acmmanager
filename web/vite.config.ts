import { execFileSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import manifest from '../extension/src/manifest.json' with { type: 'json' }

const archive = execFileSync('make', ['-s', '--no-print-directory', 'web-zip'], {
  cwd: fileURLToPath(new URL('../extension/', import.meta.url)),
  env: { ...process.env, MAKEFLAGS: '', MAKELEVEL: '0', MFLAGS: '' },
})
const filename = `acm-luogu-${manifest.version}.zip`
const fileName = 'assets/' + filename
const download = { filename, url: '/' + fileName, version: manifest.version, size: archive.length }
const serverRules = fileURLToPath(new URL('../extension/src/server.js', import.meta.url))

export default defineConfig({
  define: { __LUOGU_EXTENSION__: JSON.stringify(download) },
  plugins: [vue(), {
    name: 'luogu-download',
    // Expose the extension's own origin validator as a build-time module.
    // Its classic script remains usable by the standalone MV3 worker.
    resolveId(id) {
      if (id === 'virtual:luogu-server') return '\0' + id
    },
    load(id) {
      if (id !== '\0virtual:luogu-server') return
      this.addWatchFile(serverRules)
      return readFileSync(serverRules, 'utf8') + '\nexport const parse = TeamServer.parse;'
    },
    generateBundle() {
      this.emitFile({ type: 'asset', fileName, source: archive })
    },
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        if (req.url !== download.url || !['GET','HEAD'].includes(req.method ?? '')) return next()
        res.setHeader('Content-Type', 'application/zip')
        res.setHeader('Content-Disposition', `attachment; filename="${filename}"`)
        res.end(archive)
      })
    },
  }],
  server: { proxy: { '/api/v1': 'http://127.0.0.1:8080' } },
  preview: { proxy: { '/api/v1': 'http://127.0.0.1:8080' } },
})
