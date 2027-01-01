"""Tests the real program on fake drives (loop devices), with a small fake Debian and GitHub.
Needs root, Go, xz, dosfstools and exfatprogs:   sudo tests/run.sh"""
import subprocess as sp,os,re,json,time,urllib.request as U,hashlib,sys,shutil,signal
import web;web.serve();R=web.R
def sh(c):return sp.run(c,shell=True,capture_output=True,text=True).stdout.strip()
W=web.W
def loop(n,mb,extra=0): # extra sectors: a size that is not a multiple of 4096
    f=f'{W}/{n}.img';sh(f'rm -f {f}; truncate -s {mb*1048576+extra*512} {f}');return sh(f'losetup -fP --show {f}')
S,B,SYS,HOME=loop('stick',256,3),loop('klein',30),loop('sys',64),loop('home',400)
for d,m in((SYS,'/srv/uwsys'),(HOME,'/mnt/uwhome'),(S,'/mnt/uwstick')):
    sh(f'mkfs.ext4 -q -F -L OUD {d}; mkdir -p {m}; mount {d} {m}')
print('schijven stick',S,'klein',B,'systeem',SYS,'home',HOME)
E=dict(os.environ,UW_LOOP=','.join(x[5:] for x in(S,B,SYS,HOME)),UW_WEB='http://127.0.0.1:8099',PATH=os.environ['PATH']+':/usr/sbin')
bad=[]
import threading
def udev(): # what udev does on a real pc: make the partition's device file
    while 1:
        n=S[5:]
        try:
            for k in(1,2,3):
                x=f'/sys/block/{n}/{n}p{k}/dev';q=f'{S}p{k}'
                if os.path.exists(x):
                    a,b=map(int,open(x).read().split(':'))
                    if not os.path.exists(q) or os.stat(q).st_rdev!=os.makedev(a,b):
                        if os.path.exists(q):os.unlink(q)
                        os.mknod(q,0o60600,os.makedev(a,b))
                elif os.path.exists(q):os.unlink(q)
        except OSError:pass
        time.sleep(.02)
threading.Thread(target=udev,daemon=True).start()
def ok(n,c,x=''):
    print('OK  ' if c else 'FOUT',n,'' if c else x)
    if not c:bad.append(n)
open('/mnt/uwhome/Glyph-Stamp.sh','w').write('#!/bin/sh\necho oud\n')
sh('rm -f /tmp/uw-herstart');new=b'#!/bin/sh\necho nieuw > /tmp/uw-herstart\n';open(R+'/f/Glyph-Stamp.sh','wb').write(new)
def rel(sum,tag='v99.0.1'):web.H.stamp=[{'tag_name':tag,'prerelease':True,'assets':[{'name':'Glyph-Stamp.sh','size':len(new),'digest':'sha256:'+sum,'browser_download_url':'http://127.0.0.1:8099/f/Glyph-Stamp.sh'}]},{'tag_name':'v0.0.1','assets':[]}]
rel('0'*64 if 0 else hashlib.sha256(new).hexdigest())
P=sp.Popen([W+'/glyph-stamp-test','--home','/mnt/uwhome','--self','/mnt/uwhome/Glyph-Stamp.sh','--no-browser'],env=E,stdout=sp.PIPE,text=True)
P.stdout.readline();u=re.search(r'http\S+',P.stdout.readline())[0]
op=U.build_opener(U.ProxyHandler({}))
def st():return json.loads(op.open(u+'api/state').read())
def api(n,**q):return json.loads(op.open(U.Request(u+'api/'+n,json.dumps(q).encode())).read())
def wait(t=90):
    t0=time.time();seen=[]
    while time.time()-t0<t:
        j=st()['job']
        if j['step'] and j['step'] not in seen:seen.append(j['step'])
        if j['end']:api('clear');j['seen']=seen;return j
        time.sleep(.05)
    raise SystemExit('te lang')
def dev(p):
    for _ in range(80):
        for d in st()['drives']:
            if d['path']==p:return d['id']
        time.sleep(.1)
def sha_at(o,n):
    sh('blockdev --flushbufs '+S);f=open(S,'rb');f.seek(o);return hashlib.sha256(f.read(n)).hexdigest()
def sha(p,n):
    sh(f'blockdev --flushbufs {p}');return hashlib.sha256(open(p,'rb').read(n)).hexdigest()
def proef():
    r=sp.run(f'mount {S}p1 /mnt/uwstick && echo hallo > /mnt/uwstick/a && cat /mnt/uwstick/a; umount /mnt/uwstick',shell=True,capture_output=True,text=True)
    if 'unknown filesystem' in r.stderr:print('     (deze kernel kan dit niet openen: alleen soort bekeken)');return True
    print('    ',r.stdout.strip(),r.stderr.strip());return 'hallo' in r.stdout
try:
    i=dev(S);D=st()['drives'];ps=[d['path'] for d in D]
    ok('lijst toont stick en kleine stick',S in ps and B in ps,ps)
    ok('systeemschijf staat er niet in',SYS not in ps);ok('schijf met het programma staat er niet in',HOME not in ps)
    for _ in range(100):
        s=st()
        if not s['looking']:break
        time.sleep(.1)
    F={x['id']:x['found'] for x in s['items']}
    ok('alle 9 gevonden met controlegetal',all(f and f['safe'] and f['size'] for f in F.values()),F)
    ok('32-bit neemt 12.14',F['net32']['file']=='debian-12.14.0-i386-netinst.iso',F['net32'])
    h=lambda *a,**k:sp.run([W+'/glyph-stamp-test','helper',*a],env=E,stdin=sp.DEVNULL,capture_output=True,text=True).stdout
    before=sha(SYS,1<<20)
    import ctypes
    r=sh(f'blockdev --getsize64 {SYS}');idd=hashlib.sha256(f'{SYS}|{r}||'.encode()).hexdigest()[:20]
    ok('helper weigert systeemschijf, ook met juiste id','"gone"' in h('write','--id',idd,'--home','/mnt/uwhome') and '"gone"' in h('wipe','--id',idd) and sha(SYS,1<<20)==before)
    m0=sha(S,1<<20);ok('helper zonder data wist niets','stopped' in h('write','--id',i,'--home','/mnt/uwhome') and sha(S,1<<20)==m0)
    api('write',item='net64',drive=i,check=True,eject=False);j=wait()
    f=R+'/debian-cd/current/amd64/iso-cd/debian-13.8.0-amd64-netinst.iso';n=os.path.getsize(f)
    ok('Debian: download, schrijven, nakijken',j['end']=='done' and {'dl','write','check'}<=set(j['seen']),j)
    ok('stick is byte voor byte gelijk',sha(S,n)==hashlib.sha256(open(f,'rb').read()).hexdigest())
    ok('stond open: is eerst gesloten','/mnt/uwstick' not in open('/proc/mounts').read())
    api('write',item='net64',drive=dev(S),check=True,eject=False);j=wait();ok('tweede keer geen download','dl' not in j['seen'] and j['end']=='done',j)
    i=dev(S);api('write',item='rp6',drive=i,check=True,eject=False);j=wait();n=os.path.getsize(R+'/f/h.raw')
    ok('IMG.XZ uitgepakt en gelijk',j['end']=='done' and j['total']>=n and sha(S,n)==hashlib.sha256(open(R+'/f/h.raw','rb').read()).hexdigest(),j)
    b0=sha(B,30<<20);api('write',item='rp6',drive=dev(B),check=True,eject=False);j=wait();ok('te klein: geweigerd, niets gewist',j['code']=='small' and sha(B,30<<20)==b0,j)
    os.makedirs('/mnt/uwhome/ISO/Arch/oud',exist_ok=True);shutil.copy(R+'/f/plain.iso','/mnt/uwhome/ISO/Arch/oud/arch.iso')
    open('/mnt/uwhome/ISO/Win11.iso','wb').write(b'\0'*3000000);fs={x['name']:x for x in st()['files']}
    ok('eigen bestand in submap komt in lijst',fs['arch.iso']['rel']=='ISO/Arch/oud/arch.iso' and fs['arch.iso']['usb']);ok('Windows-ISO herkend',not fs['Win11.iso']['usb'])
    b0=sha(B,30<<20);api('write',file='ISO/Win11.iso',drive=dev(B),check=True);j=wait();ok('Windows-ISO geweigerd, niets gewist',j['code']=='notusb' and sha(B,30<<20)==b0,j)
    api('write',file='ISO/Arch/oud/arch.iso',drive=dev(B),check=False);j=wait();ok('eigen bestand geschreven',j['end']=='done' and sha(B,5<<20)==hashlib.sha256(open(R+'/f/plain.iso','rb').read(5<<20)).hexdigest(),j)
    ok('pad buiten de map geweigerd',api('write',file='../etc/passwd',drive=dev(B))['code']=='nofile')
    ok('http en verkeerde soort geweigerd',api('add',tab='iso',dev='pc64',name='x',src='ftp://a/b.iso')['code']=='link' and api('add',tab='iso',dev='pc64',name='x',src='http://127.0.0.1/x.zip')['code']=='linktype')
    api('add',tab='iso',dev='pc64',name='Kapot | x',src='https://github.com/x/bad');api('add',tab='iso',dev='pc64',name='Zonder',src='http://127.0.0.1:8099/f/plain.iso')
    own={x['name']:x['id'] for x in st()['items'] if x['own']};ok('zelf toegevoegd',set(own)=={'Kapot x','Zonder'},own)
    b0=sha(B,30<<20);api('write',item=own['Kapot x'],drive=dev(B),check=True);j=wait();ok('fout controlegetal: weggegooid, niets gewist',j['code']=='sum' and sha(B,30<<20)==b0 and not os.path.exists('/mnt/uwhome/ISO/bad.iso'),j)
    api('get',item=own['Zonder']);j=wait();ok('zonder controlegetal: melding',j['end']=='done' and j['unchecked'],j)
    for x in own.values():api('remove',item=x)
    ok('verwijderen uit lijst',not[x for x in st()['items'] if x['own']])
    p='/mnt/uwhome/ISO/debian-live-13.8.0-amd64-kde.iso';q=R+'/debian-cd/current-live/amd64/iso-hybrid/debian-live-13.8.0-amd64-kde.iso'
    open(p+'.part','wb').write(open(q,'rb').read(7000000));web.H.log.clear();api('get',item='kde');j=wait();ok('download gaat verder waar hij stopte',j['end']=='done' and web.H.log and web.H.log[0][1]=='7000000' and open(p,'rb').read()==open(q,'rb').read(),j)
    p=p.replace('kde','xfce');open(p+'.part','wb').write(b'x'*5000000);api('get',item='xfce');j=wait();ok('foute halve download: begint opnieuw',j['end']=='done',j)
    api('write',item='net64',drive=dev(S),check=True)
    while st()['job']['step']!='write':time.sleep(.01)
    api('stop');j=wait();ok('stoppen tijdens schrijven',j['code']=='stopped' and j['touched'],j);ok('gestopte stick lijkt niet af (geen opstartcode)',open(S,'rb').read(512)==b'\0'*512)
    api('get',all=True);j=wait();s=st();ok('alles downloaden',j['end']=='done' and all(x['found']['have'] for x in s['items']),j)
    for k,t in(('exfat','exfat'),('fat32','vfat'),('ext4','ext4')):
        api('wipe',drive=dev(S),fs=k);j=wait();time.sleep(.2);ok('leegmaken '+k,j['end']=='done' and proef() and sh(f'blkid -p -o value -s TYPE {S}p1')==t,(j,sh(f'blkid -p {S}p1; ls /dev/loop*')))
    # ---- partitions
    def D(p=S):
        time.sleep(.3)
        for _ in range(60):
            x=[d for d in st()['drives'] if d['path']==p]
            if x and st()['job'] is None:return x[0]
            time.sleep(.1)
    def fresh(n):
        for _ in range(60):
            d=D()
            if len(d['parts'])==n:return d
            time.sleep(.1)
        return d
    def do(**q):
        r=api('part',drive=D()['id'],**q)
        return r if r['code'] else wait()
    G=1<<20
    for tb in('gpt','dos'):
        j=do(op='table',table=tb);d=fresh(0);ok(tb+': nieuwe indeling',j['end']=='done' and d['table']==tb and len(d['gaps'])==1,(j,d))
        for k,fs in enumerate(('ext4','fat32')):
            g=d['gaps'][-1];j=do(op='add',start=g['start'],size=40*G,fs=fs,label='Deel'+str(k));d=fresh(k+1)
            p=d['parts'][-1];ok(f'{tb}: partitie {fs}',j['end']=='done' and p['start']==g['start'] and p['size']==40*G and sh('blkid -p -o value -s TYPE '+p['path'])==fs.replace('fat32','vfat'),(j,d))
        a,b=d['parts'];keep=sha_at(a['start'],a['size'])
        j=do(op='format',num=b['num'],start=b['start'],size=b['size'],fs='ntfs',label='Win');ok(tb+': naar NTFS, buur blijft gelijk',j['end']=='done' and sh('blkid -p -o value -s TYPE '+b['path'])=='ntfs' and sha_at(a['start'],a['size'])==keep,j)
        ok(tb+': verkeerde plaats geweigerd',do(op='delete',num=a['num'],start=b['start'],size=b['size'])['code']=='changed' and do(op='add',start=a['start'],size=40*G,fs='ext4')['code']=='changed')
        j=do(op='delete',num=b['num'],start=b['start'],size=b['size']);d=fresh(1);ok(tb+': verwijderen, buur blijft gelijk',j['end']=='done' and len(d['parts'])==1 and sha_at(a['start'],a['size'])==keep,(j,d))
    sys0=sha(SYS,1<<20);ok('partities: systeemschijf geweigerd','"gone"' in h('part','--id',idd,'--op','table','--table','gpt') and sha(SYS,1<<20)==sys0)
    s=st();ok('nieuwe versie gemeld',s['newer'] and s['newer']['version']=='99.0.1' and s['newer']['can'],s['newer'])
    ok('niets vanzelf vervangen',b'oud' in open('/mnt/uwhome/Glyph-Stamp.sh','rb').read())
    open(R+'/f/Glyph-Stamp.sh','wb').write(new[:-2]+b'!\n');api('update');j=wait();ok('foute update geweigerd, oude blijft',j['code']=='sum' and b'oud' in open('/mnt/uwhome/Glyph-Stamp.sh','rb').read() and not os.path.exists('/mnt/uwhome/Glyph-Stamp.sh.new'),j)
    open(R+'/f/Glyph-Stamp.sh','wb').write(new);api('update');j=wait();s=st();ok('bijgewerkt',j['end']=='done' and open('/mnt/uwhome/Glyph-Stamp.sh','rb').read()==new and s['updated'] and not s['newer'],j)
    try:c=op.open(U.Request(u+'api/state',headers={'Host':'evil.com'})).status
    except Exception as e:c=e.code
    ok('andere website komt er niet in',c==404)
    # ---- keep a whole drive
    Z=256*1048576+3*512;I='/mnt/uwhome/IMG/'
    api('wipe',drive=dev(S),fs='ext4');wait();time.sleep(.3);sh(f'mount {S}p1 /mnt/uwstick; echo bewaard > /mnt/uwstick/a; head -c 9000000 /dev/urandom > /mnt/uwstick/b; sync')
    w0=sha(S,1<<20);api('save',drive=dev(S));j=wait();one=sha(S,Z);bk=j['name'];st0=[x for x in st()['files'] if x['name']==bk]
    ok('bewaren: klaar en nagekeken',j['end']=='done' and {'save','check'}<=set(j['seen']) and bk.startswith('backup-') and bk.endswith('.img.gz') and j['out']<20e6,j)
    ok('bewaren: exact dezelfde inhoud, niets gewist',sh(f'zcat {I}{bk} | sha256sum').split()[0]==one and w0==sha(S,1<<20))
    ok('bewaren: staat in de lijst, met de echte grootte',st0 and st0[0]['full']==Z,st0)
    ok('bewaren: staat niet bij oude versies',not any('backup' in x['name'] for x in st()['old']))
    b0=sha(B,30<<20);api('write',file='IMG/'+bk,drive=dev(B),check=True);j=wait();ok('terugzetten op kleinere: geweigerd, niets gewist',j['code']=='small' and sha(B,30<<20)==b0,j)
    api('wipe',drive=dev(S),fs='exfat');wait();api('write',file='IMG/'+bk,drive=dev(S),check=True);j=wait();ok('terugzetten: byte voor byte gelijk, tot het einde',j['end']=='done' and sha(S,Z)==one,j)
    web.H.down=False;api('save',drive=dev(S))
    while st()['job']['step']!='save' and not st()['job']['end']:time.sleep(.002)
    api('stop');j=wait();ok('bewaren stoppen: niets achtergelaten',j['code'] in('stopped','') and not [x for x in os.listdir(I) if x.endswith('.part')],j)
    sh(f'cat /dev/zero > {I}vol; sync; truncate -s -3M {I}vol; sync');n0=len(os.listdir(I));api('save',drive=dev(S));j=wait();ok('bewaren: schijf vol',j['code']=='space' and len(os.listdir(I))==n0,j);os.unlink(I+'vol')
    ok('bewaren: systeemschijf geweigerd','"gone"' in h('read','--id',idd,'--home','/mnt/uwhome'))
    # ---- old versions
    I='/mnt/uwhome/ISO/';note=lambda n:open(I+n+'.sha256','w').write('0'*64+'  '+n+'\n')
    for n in('glyph-0.9.8-amd64.iso','glyph-0.10.0-amd64.iso','glyph-0.9.7-amd64.iso','debian-13.7.0-arm64-netinst.iso','debian-live-13.7.0-amd64-gnome.iso'):open(I+n,'w').write('oud')
    for n in('glyph-0.9.8-amd64.iso','glyph-0.10.0-amd64.iso','debian-13.7.0-arm64-netinst.iso'):note(n)
    os.makedirs(I+'Bewaar',exist_ok=True);shutil.copy(I+'glyph-0.9.8-amd64.iso',I+'Bewaar/')
    o={x['name'] for x in st()['old']};ok('oude versies: alleen eigen downloads die ouder zijn',o=={'glyph-0.9.8-amd64.iso','debian-13.7.0-arm64-netinst.iso'},o)
    api('clean',files=['ISO/glyph-0.9.9-amd64.iso','ISO/glyph-0.9.7-amd64.iso','../Glyph-Stamp.sh','ISO/Win11.iso']);ok('nieuwste en eigen bestanden kan je zo niet wissen',all(os.path.exists(I+x) for x in('glyph-0.9.9-amd64.iso','glyph-0.9.7-amd64.iso','Win11.iso')) and os.path.exists('/mnt/uwhome/Glyph-Stamp.sh'))
    api('clean',files=['ISO/glyph-0.9.8-amd64.iso']);ok('gekozen oude weg, rest blijft',not os.path.exists(I+'glyph-0.9.8-amd64.iso') and not os.path.exists(I+'glyph-0.9.8-amd64.iso.sha256') and os.path.exists(I+'Bewaar/glyph-0.9.8-amd64.iso') and len(st()['old'])==1)
    os.rename(I+'debian-13.8.0-arm64-netinst.iso',I+'weg');ok('zonder de nieuwe blijft de oude',not st()['old'])
    # ---- looking for a newer Glyph Stamp by hand, and without internet
    ok('nagekeken',st()['checked']=='ok')
    def look():
        api('look');time.sleep(.3)
        while st()['looking']:time.sleep(.1)
        return {x['id']:x['found'] for x in st()['items']}
    web.H.down=True;f=look()['kde'];ok('zonder internet: wat er al is, blijft bruikbaar',f['have'] and f['err']=='net' and st()['checked']=='err',f)
    api('write',item='kde',drive=dev(S),check=True);j=wait();ok('zonder internet schrijven',j['end']=='done',j)
    web.H.down=False;f=look()['kde'];ok('weer internet',f['have'] and not f['err'] and st()['checked']=='ok',f)
    api('restart');ok('opnieuw starten: oude stopt, nieuwe start',P.wait(5)==0 and any(os.path.exists('/tmp/uw-herstart') or time.sleep(.1) for _ in range(50)))
finally:
    P.poll() is None and P.kill()
    for m in('/srv/uwsys','/mnt/uwhome','/mnt/uwstick'):sh('umount '+m)
    for d in(S,B,SYS,HOME):sh('losetup -d '+d)
print('FOUTEN:',bad)
sys.exit(bool(bad))
