"""One-off verification of a released 1.4.0 client against the live 1.5.0 release."""
import hashlib
import json
import os
import platform
import subprocess as sp
import sys
import tempfile
import time
import urllib.request as web
from pathlib import Path

mac = sys.platform == 'darwin'
arch = 'arm64' if platform.machine() in ('aarch64','arm64') else 'x64'
name = ('Pulse-macOS-'+arch+'.zip') if mac else ('Pulse-Linux-'+arch+'.tar.gz')
expected = {
 'Pulse-macOS-arm64.zip':'ee41c6d7fd2589386baa93990e43ac25adc5fea3944f4ff01971bce2260827a1',
 'Pulse-macOS-x64.zip':'36d1bd7f0075ac0702713be04ae25b51656c327d0d568fce22a5e621a75c3330',
 'Pulse-Linux-x64.tar.gz':'5412d42c040abee8df1824897953f4a69ebe046199c23a1778153686172de3a8',
}
http = web.build_opener(web.ProxyHandler({}))


def api(action=None):
    ep=json.loads((profile/'instance.json').read_bytes())
    url=f"http://127.0.0.1:{ep['Port']}/control"
    body=json.dumps({'Action':action}).encode() if action else None
    with http.open(web.Request(url,body,{'X-Pulse':ep['Key']}),timeout=45) as res:
        return json.load(res)


def wait(version):
    for _ in range(240):
        try:
            view=api()
            if view['Version']==version:
                return view
            if view['Update']['Problem']:
                raise RuntimeError(view['Update']['Problem'])
        except (OSError,ValueError):
            pass
        time.sleep(.25)
    raise RuntimeError('No restart')


with tempfile.TemporaryDirectory() as tmp:
    root=Path(tmp).resolve()
    env=dict(os.environ, HOME=tmp, PULSE_TEST_DIR=tmp, XDG_CONFIG_HOME=tmp+'/cfg', CODEX_HOME=tmp+'/.codex')
    archive=root/name
    sp.run(['curl','-fsSL','--retry','3','-o',str(archive),'https://github.com/thegglion/pulse-guard/releases/download/v1.4.0/'+name],check=True)
    assert hashlib.sha256(archive.read_bytes()).hexdigest()==expected[name]
    cmd=['ditto','-x','-k',str(archive),tmp] if mac else ['tar','xzf',str(archive),'-C',tmp]
    sp.run(cmd,check=True)
    binary=root/('Pulse.app/Contents/MacOS/Pulse' if mac else 'Pulse')
    profile=(root/'Library/Application Support' if mac else root/'cfg')/'pulse-guard'
    profile.mkdir(parents=True,mode=0o700)
    prefs=profile/'preferences.json'
    prefs.write_text('{"ManualOnly":true,"Muted":true,"GuardMuted":true}')
    original=prefs.read_bytes()
    old=sp.Popen([str(binary),'--headless'],env=env,stdout=sp.DEVNULL)
    try:
        wait('1.4.0')
        check=api('check')['Update']
        print('Published 1.4.0 sees',check['Latest'],check['Problem'],flush=True)
        assert check['Latest']=='1.5.0'
        assert api('install')['Update']['Phase']
        current=wait('1.5.0')
        assert prefs.read_bytes()==original and current['Update']['Result']
        check=api('check')['Update']
        assert check['Latest']=='1.5.0' and not any(check[k] for k in ('Offered','URL','Installed','Problem'))
        print('Live package upgrade passed on',sys.platform,arch,'preferences preserved, no repeat offer',flush=True)
    finally:
        sp.run([str(binary),'--stop'],env=env,timeout=10)
        old.wait(timeout=15)
        time.sleep(2)
    sp.run([sys.executable,'tests/window.py',str(binary)],check=True)
