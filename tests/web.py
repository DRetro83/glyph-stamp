import http.server,json,os,re,hashlib,threading
W=os.path.join(os.path.dirname(os.path.abspath(__file__)),'work');R=W+'/web';A=R+'/api/repos'
os.makedirs(R+'/f',exist_ok=True)
def blob(n,mb,boot=True):
    b=bytearray(os.urandom(mb*1048576+2048))
    if boot:b[510:512]=b'\x55\xaa'
    open(R+n,'wb').write(b);return hashlib.sha256(b).hexdigest()
for a in ['gnome','kde','xfce']:
    pass
d=R+'/debian-cd/current-live/amd64/iso-hybrid';os.makedirs(d,exist_ok=True)
open(d+'/SHA256SUMS','w').write(''.join(f"{blob(d[len(R):]+'/debian-live-13.8.0-amd64-'+x+'.iso',24)}  debian-live-13.8.0-amd64-{x}.iso\n" for x in['gnome','kde','xfce']))
for a in ['amd64','arm64','armhf']:
    d=R+f'/debian-cd/current/{a}/iso-cd';os.makedirs(d,exist_ok=True);n=f'debian-13.8.0-{a}-netinst.iso'
    open(d+'/SHA256SUMS','w').write(blob(d[len(R):]+'/'+n,90 if a=='amd64' else 9)+'  '+n+'\n'+'0'*64+'  debian-edu-13.8.0-amd64-netinst.iso\n')
d=R+'/cdimage/archive/12.14.0/i386/iso-cd';os.makedirs(d,exist_ok=True);n='debian-12.14.0-i386-netinst.iso'
open(d+'/SHA256SUMS','w').write(blob(d[len(R):]+'/'+n,9)+'  '+n+'\n')
g=blob('/f/glyph-0.9.9-amd64.iso',40)
os.system(f'cd {R}/f && head -c 52428800 /dev/urandom > h.raw && head -c 20000000 /dev/zero >> h.raw && xz -T2 -0 -k -f -c h.raw > glyph-handheld-rp6-20261228.img.xz')
bad=blob('/f/bad.iso',5);blob('/f/plain.iso',5)
hx=hashlib.sha256(open(R+'/f/glyph-handheld-rp6-20261228.img.xz','rb').read()).hexdigest()
class H(http.server.BaseHTTPRequestHandler):
    log=[];stamp=[];down=False
    def log_message(s,*a):pass
    def do_HEAD(s):s.do_GET(True)
    def do_GET(s,head=False):
        b='http://127.0.0.1:8099';p=s.path
        if H.down:s.send_error(503);return
        def js(o):
            x=json.dumps(o).encode();s.send_response(200);s.send_header('Content-Length',str(len(x)));s.end_headers();s.wfile.write(x)
        as_=lambda n,dg,t:{'name':n,'size':os.path.getsize(R+'/f/'+n),'digest':dg,'browser_download_url':b+'/f/'+n,'updated_at':t}
        if p.startswith('/api/repos/DRetro83/glyph/'):return js([{'tag_name':'deb','assets':[]},{'tag_name':'glyph-iso','prerelease':True,'assets':[as_('glyph-0.9.9-amd64.iso','sha256:'+g,'2026-12-20T00:00:00Z')]}])
        if p.startswith('/api/repos/DRetro83/glyph-handheld/'):return js([{'tag_name':'rp6','assets':[as_('glyph-handheld-rp6-20261228.img.xz','sha256:'+hx,'2026-12-20T00:00:00Z')]}])
        if p.startswith('/api/repos/DRetro83/glyph-stamp/'):return js(H.stamp)
        if p.startswith('/api/repos/x/bad/'):return js([{'tag_name':'v1','assets':[as_('bad.iso','sha256:'+'a'*64,'2026-12-20T00:00:00Z')]}])
        if p=='/cdimage/archive/':x=b'<a href="12.9.0/">x</a><a href="12.14.0/">x</a><a href="11.11.0/">';s.send_response(200);s.end_headers();s.wfile.write(x);return
        f=R+p
        if not os.path.isfile(f):s.send_error(404);return
        d=open(f,'rb').read();m=re.match(r'bytes=(\d+)-',s.headers.get('Range',''));c=200
        if m:H.log.append((p,m[1]));k=int(m[1]);s.send_response(206);s.send_header('Content-Range',f'bytes {k}-{len(d)-1}/{len(d)}');d=d[k:]
        else:s.send_response(200)
        s.send_header('Content-Length',str(len(d)));s.end_headers()
        if head:return
        import time
        for i in range(0,len(d),1<<20):
            s.wfile.write(d[i:i+(1<<20)]);time.sleep(float(os.environ.get("SLOW",".004")))
def serve():
    http.server.ThreadingHTTPServer.handle_error=lambda *a:None
    s=http.server.ThreadingHTTPServer(('127.0.0.1',8099),H);threading.Thread(target=s.serve_forever,daemon=True).start()
