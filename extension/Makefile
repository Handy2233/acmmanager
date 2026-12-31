# Standalone, reproducible packaging. No npm install and no external assets.
TEAM_ORIGIN ?= http://127.0.0.1:8080
export TEAM_ORIGIN

define PACKAGE_EXTENSION
import io, ipaddress, json, os, pathlib, re, sys, urllib.parse, zipfile
path = pathlib.Path
web = sys.argv[1:] == ['--web']
meta = json.loads(path('src/manifest.json').read_text())
origin = (meta['homepage_url'] if web else os.environ['TEAM_ORIGIN']).rstrip('/')
u = urllib.parse.urlsplit(origin)
host = u.hostname or ''
try:
    ip = ipaddress.IPv4Address(host)
    local = any(ip in ipaddress.ip_network(cidr) for cidr in ('127.0.0.1/32','10.0.0.0/8','172.16.0.0/12','192.168.0.0/16'))
except ValueError:
    local = host == 'localhost'
if not (u.scheme == 'https' or (u.scheme == 'http' and local)) or not re.fullmatch(r'[a-z0-9-]+(?:\.[a-z0-9-]+)*',host) or origin != u.scheme+'://'+host+(':'+str(u.port) if u.port else ''):
    raise SystemExit('TEAM_ORIGIN must use HTTPS, loopback HTTP or private LAN IPv4 HTTP')
if any(host == domain or host.endswith('.'+domain) for domain in ('luogu.com.cn','luogu.com','luogu.org','luogu.cn','lgapi.cn')):
    raise SystemExit('Use the team origin')
meta['homepage_url'] = origin+'/'
meta['host_permissions'] = [u.scheme+'://'+host+'/*']
dst = path('../dist') / ('acm-luogu-'+meta['version'])
if not web:
    dst.mkdir(mode=0o755, parents=True,exist_ok=True)
archive = io.BytesIO()
with zipfile.ZipFile(archive,'w') as z:
    for name in ['manifest.json','observe.js','server.js','worker.js','popup.html','popup.css','popup.js','settings.html','settings.css','settings.js']:
        data = (json.dumps(meta,ensure_ascii=False,indent=2)+'\n').encode() if name=='manifest.json' else (path('src')/name).read_bytes()
        if not web:
            (dst/name).write_bytes(data)
        z.writestr(zipfile.ZipInfo(name),data,compress_type=zipfile.ZIP_DEFLATED)
if web:
    sys.stdout.buffer.write(archive.getvalue())
else:
    path(str(dst)+'.zip').write_bytes(archive.getvalue())
    print(f'{dst}.zip  {origin}')
endef
export PACKAGE_EXTENSION

.PHONY: package web-zip
package:
	@python3 -c "$$PACKAGE_EXTENSION"

# Emit a generic ZIP without reading a previous build or overwriting a custom one.
web-zip:
	@python3 -c "$$PACKAGE_EXTENSION" --web
