"""Verify the bundled native webview runs the panel and widget without an external browser."""
import json
import os
from pathlib import Path
import subprocess as sp
import sys
import tempfile
import time
import urllib.request as web

binary = Path(sys.argv[1]).resolve()
mac = sys.platform == 'darwin'
http = web.build_opener(web.ProxyHandler({}))


def wait_for(signal):
    for _ in range(180):
        if signal in log.read_text(errors='replace'):
            return
        if proc.poll() is not None:
            break
        time.sleep(.25)
    raise RuntimeError(f"Native UI did not send {signal}. Exit {proc.poll()}")


with tempfile.TemporaryDirectory(prefix='pulse-native-') as name:
    root = Path(name).resolve()
    env = dict(os.environ, HOME=name, MESA_SHADER_CACHE_DISABLE='true', XDG_CONFIG_HOME=str(root/'config'),
               CODEX_HOME=str(root/'.codex'), PULSE_TEST_DIR=name, BROWSER='/usr/bin/false')
    profile = (root/'Library/Application Support' if mac else root/'config')/'pulse-guard'
    profile.mkdir(parents=True, mode=0o700)
    (profile/'preferences.json').write_text('{"ManualOnly":true,"Muted":true}')
    log = root/'native.log'
    with log.open('wb') as errors:
        proc = sp.Popen([str(binary)], env=env, stderr=errors, stdout=sp.DEVNULL)
        try:
            wait_for('pulse-window-ready')
            ep = json.loads((profile/'instance.json').read_bytes())
            base = f"http://127.0.0.1:{ep['Port']}/"
            for cmd in ('show', 'widget'):
                req = web.Request(base+cmd, b'{}', {'X-Pulse': ep['Key']})
                with http.open(req, timeout=5) as response:
                    assert response.status == 200
            wait_for('pulse-widget-ready')
            sp.run([str(binary), '--stop'], env=env, timeout=10, check=True)
            assert proc.wait(timeout=15) == 0
            print('Native window, second activation, widget and shutdown passed.')
            time.sleep(1)  # Let WebKit subprocesses release the test profile.
        finally:
            if proc.poll() is None:
                proc.terminate()
                proc.wait(timeout=10)
