# Standalone, reproducible packaging. No npm install and no external assets.
TEAM_ORIGIN ?= http://127.0.0.1:8080
export TEAM_ORIGIN

define PACKAGE_EXTENSION
import json, os, pathlib, re, urllib.parse, zipfile
path = pathlib.Path
origin = os.environ['TEAM_ORIGIN'].rstrip('/')
u = urllib.parse.urlsplit(origin)
host = u.hostname or ''
local = host in ('localhost', '127.0.0.1')
if not (u.scheme == 'https' or (u.scheme == 'http' and local)) or not re.fullmatch(r'[a-z0-9-]+(?:\.[a-z0-9-]+)*',host) or origin != u.scheme+'://'+host+(':'+str(u.port) if u.port else ''):
    raise SystemExit('TEAM_ORIGIN must be an HTTPS origin or a loopback HTTP origin')
if any(host == domain or host.endswith('.'+domain) for domain in ('luogu.com.cn','luogu.com','luogu.org','lgapi.cn')):
    raise SystemExit('Use the team origin')
meta = json.loads(path('src/manifest.json').read_text())
meta['homepage_url'] = origin+'/'
meta['host_permissions'] = [u.scheme+'://'+host+'/*']
meta['content_security_policy']['extension_pages'] = "default-src 'self'; script-src 'self'; object-src 'none'; connect-src "+origin
dst = path('../dist') / ('acm-luogu-'+meta['version'])
dst.mkdir(mode=0o755, parents=True,exist_ok=True)
with zipfile.ZipFile(str(dst)+'.zip','w') as z:
    for name in ['manifest.json','observe.js','worker.js','popup.html','popup.css','popup.js']:
        data = (json.dumps(meta,ensure_ascii=False,indent=2)+'\n').encode() if name=='manifest.json' else (path('src')/name).read_bytes()
        (dst/name).write_bytes(data)
        z.writestr(zipfile.ZipInfo(name),data,compress_type=zipfile.ZIP_DEFLATED)
print(f'{dst}.zip  {origin}')
endef
export PACKAGE_EXTENSION

.PHONY: package
package:
	@python3 -c "$$PACKAGE_EXTENSION"
