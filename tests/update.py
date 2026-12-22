"""Boot a disposable older client and update it to the real release package."""
import ctypes
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess as sp
import sys
import tempfile
import time
import urllib.request as web

win = sys.platform == 'win32'
mac = sys.platform == 'darwin'
auto = '--auto' in sys.argv
base = Path(__file__).resolve().parents[1]
package = Path(sys.argv[1]).resolve()
version = sp.check_output([sys.argv[2], '--pulse-version'], text=True).split()[0].split('/')[1]
assert package.is_file()
prefix = '/api/' if win else '/'
http = web.build_opener(web.ProxyHandler({}))


def wait_for(fn, timeout=40):
    until = time.monotonic() + timeout
    while time.monotonic() < until:
        try:
            if value := fn():
                return value
        except (OSError, ValueError):
            pass
        time.sleep(.2)
    raise RuntimeError("timeout waiting for " + fn.__name__)


def api(action=None):
    ep = json.loads((profile/'instance.json').read_bytes())
    url = f"http://127.0.0.1:{ep['Port']}{prefix}control"
    data = json.dumps({'Action': action}).encode() if action else None
    with http.open(web.Request(url, data, {'X-Pulse': ep['Key']}), timeout=5) as res:
        return json.load(res)


def close_test():
    if win:
        user = ctypes.WinDLL("user32")
        owner = ctypes.c_uint32()
        find = user.FindWindowExW
        find.restype = ctypes.c_void_p
        find.argtypes = [ctypes.c_void_p, ctypes.c_void_p, ctypes.c_wchar_p, ctypes.c_wchar_p]
        handle = None
        while handle := find(None, handle, 'SystrayClass', None):
            handle_ptr = ctypes.c_void_p(handle)
            user.GetWindowThreadProcessId(handle_ptr, ctypes.byref(owner))
            status = sp.check_output(['powershell.exe', '-NoProfile', '-Command',
                                      f'(Get-Process -Id {owner.value}).Path'], text=True).strip()
            if os.path.normcase(status) == os.path.normcase(str(exe)):
                user.PostMessageW(handle_ptr, 16, 0, 0)
                return True
        return False
    sp.run([str(exe), '--stop'], env=env, check=True, timeout=12)
    return True


def booted():
    state = api()
    return state if state['Version'] == version else None


def failed_check():
    state = api()['Update']
    return state['Problem'] and not state['Phase']


with tempfile.TemporaryDirectory(prefix='pulse-test-') as tmp:
    root = Path(tmp).resolve()
    app = root / 'Pulse Test'
    app.mkdir()
    home = root / 'home'
    home.mkdir()
    env = dict(os.environ, HOME=str(home), CODEX_HOME=str(home/'.codex'),
               XDG_CONFIG_HOME=str(home/'config'), PULSE_TEST_DIR=str(root/'profile'),
               FIXTURE_PACKAGE=str(root/package.name), FIXTURE_VERSION=version)
    fixture = Path(env['FIXTURE_PACKAGE'])
    shutil.copyfile(package, fixture)
    profile = root/'profile' if win else (home/'Library/Application Support' if mac else home/'config')/'pulse-guard'
    profile.mkdir(mode=0o700, parents=True)
    prefs = profile/'preferences.json'
    prefs.write_text('{"Muted":true,"ManualOnly":true,"GuardMuted":true}')
    if auto:
        env['FIXTURE_IDLE'] = str(root/'idle')
        prefs.write_text('{"Muted":true,"AutoInstall":true,"GuardMuted":true}')
    original = prefs.read_bytes()
    exe = app / ('Pulse.exe' if win else 'Pulse')
    if mac:
        bundle = app/'Pulse.app'
        exe = bundle/'Contents/MacOS/Pulse'
        exe.parent.mkdir(parents=True)
        shutil.copyfile(base/'portable/Info.plist', bundle/'Contents/Info.plist')
    overlay = root/'overlay.json'
    overlay.write_text(json.dumps({'Replace': {
        str(base/'internal/desktop/update_fixture.go'): str(base/'tests/fixture.go.txt')}}))
    flags = '-s -w -X pulse/internal/desktop.Version=1.2.9'
    if win:
        flags += ' -H=windowsgui'
    sp.run(['go', 'build', '-trimpath', '-buildvcs=false', '-overlay', str(overlay),
            '-ldflags', flags, '-o', str(exe), '.' if win else './portable'], cwd=base, check=True)
    if mac:
        sp.run(['codesign', '--force', '--sign', '-', str(bundle)], check=True)
    before = hashlib.sha256(exe.read_bytes()).digest()
    proc = sp.Popen([str(exe), '--headless'], env=env, stdout=sp.DEVNULL)
    try:
        assert wait_for(api)['Version'] == '1.2.9'
        assert api("check")['Update']['Latest'] == version
        if auto:
            assert not api()['Update']['Phase']
            (root/'idle').touch()
        else:
            corrupt = Path(str(fixture)+'.bad')
            corrupt.touch()
            assert api("install")['Update']['Phase']
            wait_for(failed_check)
            assert before == hashlib.sha256(exe.read_bytes()).digest()
            assert api()['Version'] == '1.2.9'
            print('Rejected changed package, old client still running', flush=True)
            corrupt.unlink()
            assert api("install")['Update']['Phase']
        proc.wait(timeout=70)
        state = wait_for(booted)
        assert state['Update']['Result'] and state['Prefs']['Muted'] and state['Prefs']['AutoInstall' if auto else 'ManualOnly']
        assert not state['Update']['URL'] and not state['Update']['Offered'] and not state['Update']['Installed']
        assert prefs.read_bytes() == original
        assert before != hashlib.sha256(exe.read_bytes()).digest()
        assert json.loads((profile/'installation.json').read_bytes())['Version'] == version
        print('Updated in place, restarted, preferences preserved', flush=True)
    finally:
        if (profile/'instance.json').exists():
            wait_for(close_test, 10)
            wait_for(lambda: not (profile/'instance.json').exists(), 10)
        if proc.poll() is None:
            proc.terminate()
            proc.wait(timeout=8)
        time.sleep(.7)
