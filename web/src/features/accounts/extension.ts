import { parse } from 'virtual:luogu-server'
import { strFromU8, strToU8, unzipSync, zipSync } from 'fflate'

// Injected alongside the ZIP by the Vite build, including in development.
declare const __LUOGU_EXTENSION__: {
  filename: string
  url: string
  version: string
  size: number
}

export const luoguExtension = __LUOGU_EXTENSION__

// The browser knows the external origin even behind a reverse proxy. Never
// accept a download target from a link parameter or include a session URL.
function currentServer() {
  try {
    return parse(window.location.origin)
  } catch {
    return null
  }
}

export const defaultServer = currentServer()

export function prepareExtension(bytes: Uint8Array) {
  if (!defaultServer) return bytes
  const seen = new Set<string>()
  let remaining = 1024 * 1024
  const files = unzipSync(bytes, {
    filter({ name, originalSize }) {
      remaining -= originalSize
      if (remaining < 0 || seen.has(name) || !/^[\w-]+\.(js|json|html|css)$/.test(name)) {
        throw new Error('插件文件异常')
      }
      seen.add(name)
      return true
    },
  })
  const manifest = JSON.parse(strFromU8(files['manifest.json']))
  if (manifest.manifest_version !== 3 || manifest.version !== luoguExtension.version) {
    throw new Error('插件版本不匹配')
  }
  manifest.homepage_url = defaultServer.origin + '/'
  manifest.host_permissions = [defaultServer.pattern]
  files['manifest.json'] = strToU8(JSON.stringify(manifest, null, 2) + '\n')
  return zipSync(files, { mtime: new Date(1980, 0, 1) })
}
