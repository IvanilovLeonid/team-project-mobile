"""Bundle the same UI and Go WebAssembly for an offline desktop demonstration."""
from pathlib import Path
import base64

build=Path(__file__).parent/'build'
web=build/'web'
def data(name):
    return base64.b64encode((web/name).read_bytes()).decode('ascii')
page=(web/'index.html').read_text()
page=page.replace("img-src 'self'; style-src 'self'", "img-src 'self' data:; style-src 'self' 'unsafe-inline'")
page=page.replace('<link rel="stylesheet" href="style.css">','<style>'+(web/'style.css').read_text()+'</style>')
page=page.replace('<script defer src="wasm_exec.js"></script><script defer src="app.js"></script>', '')
js=(web/'app.js').read_text()
for name in ['room.svg','lake.svg']:
    js=js.replace('src="'+name+'"','src="data:image/svg+xml;base64,'+data(name)+'"')
js=js.replace("await (await fetch('engine.wasm')).arrayBuffer()", "Uint8Array.from(atob('"+data('engine.wasm')+"'),c=>c.charCodeAt(0))")
page=page.replace('</body>','<script>'+(web/'wasm_exec.js').read_text()+'</script><script>'+js+'</script></body>')
(build/'Luchshaya.html').write_text(page)
