// Deployment metadata is injected into the served index, never bundled with
// credentials. A standalone Vite development server uses generic labels.
function readMeta(name: string): string {
  return document.querySelector<HTMLMetaElement>(`meta[name="${name}"]`)?.content.trim() ?? ''
}

export const teamName = readMeta('acm-team')
export const version = readMeta('acm-version')
