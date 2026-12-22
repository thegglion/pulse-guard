"""Run with Playwright, a dedicated Chromium test binary and an exported Pulse folder.

python tests/browser.py /path/to/chromium /path/to/export
Only synthetic EVM providers and intercepted pages. No user profiles or wallets.
"""
import json
from pathlib import Path
import sys
import tempfile

from playwright.sync_api import sync_playwright, Error

binary, extension = map(lambda value: Path(value).resolve(strict=True), sys.argv[1:])
rules = json.loads((extension / "rules.json").read_text())
fixture = """<!doctype html><script>
window.sent=0
window.mock={request(arg){window.sent++;return 'mock'}}
window.ethereum=window.mock
window.dispatchEvent(new Event('ethereum#initialized'))
</script><body>test</body>"""
call = """async (method)=>{try{
 const result=await ethereum.request({method,params:[{data:'0x095ea7b3'+'0'.repeat(24)+'1'.repeat(40)+'f'.repeat(64)}]})
 return [result,window.sent]
}catch(e){return [e.code,window.sent]}}"""
dialogs = []


def deny(dialog):
    dialogs.append(dialog.message)
    dialog.dismiss()


with tempfile.TemporaryDirectory() as tmp, sync_playwright() as pw:
    ctx = pw.chromium.launch_persistent_context(
        tmp, executable_path=str(binary), headless=True,
        ignore_default_args=["--disable-extensions"],
        args=["--disable-background-networking", "--no-proxy-server",
              "--host-resolver-rules=MAP * 127.0.0.1",
              "--disable-extensions-except=" + str(extension),
              "--load-extension=" + str(extension)])
    try:
        ctx.set_default_timeout(6000)
        manager = ctx.new_page()
        manager.goto("chrome://extensions/")
        card = manager.locator("extensions-item").filter(has_text="Pulse Guard").first
        ext_id = card.get_attribute("id")
        assert ext_id
        popup = ctx.new_page()
        popup.goto(f"chrome-extension://{ext_id}/popup.html")
        popup.wait_for_selector("section.ok #filter")
        ctx.route("**/*", lambda route: route.fulfill(body=fixture, content_type="text/html"))
        for index in range(2):
            tab = ctx.new_page()
            tab.on("dialog", deny)
            tab.goto(f"https://page{index}.test/")
            for visit in range(2):
                count = len(dialogs)
                assert tab.evaluate(call, "eth_sendTransaction") == [4001, 0]
                assert len(dialogs) == count + 1 and "НЕОГРАНИЧЕННЫЙ" in dialogs[-1]
                assert tab.evaluate(call, "eth_sign") == [4001, 0]
                assert tab.evaluate(call, "eth_chainId") == ["mock", 1]
                assert len(dialogs) == count + 1
                tab.reload()
        tab.bring_to_front()
        popup.evaluate("inspectTab()")
        assert "совместимый" in popup.inner_text("#wallet"), popup.inner_text("body")
        tab.evaluate("""()=>{window.other={request(){window.sent++;return 'mock'}}
         window.dispatchEvent(new CustomEvent('eip6963:announceProvider',{detail:{provider:other}}))}""")
        assert tab.evaluate(call.replace("ethereum.request", "other.request"), "personal_sign") == [4001, 0]
        tab.evaluate("""()=>{const f=document.createElement('iframe')
            f.src='https://embedded.test/';document.body.append(f)}""")
        tab.frame_locator("iframe").locator("body").wait_for()
        count = len(dialogs)
        assert tab.frames[-1].evaluate(call, "eth_sendTransaction") == [4001, 0]
        tab.goto("http://insecure.test/")
        assert tab.evaluate(call, "personal_sign") == [4001, 0]
        assert len(dialogs) == count
        tab.goto("https://metamask-verify.test/")
        tab.wait_for_selector("body > div", state="attached")
        assert tab.evaluate("document.elementFromPoint(16,16)===document.body.firstElementChild")
        popup.evaluate("inspectTab()")
        assert "подделку" in popup.inner_text("#tab")
        print("OK: filter status, popup, tabs, reloads, EIP-6963, HTTP, iframe, lookalike")
        ctx.unroute_all()
        # Loopback resolver prevents contact with any actual phishing site.
        for rule in (rules[0], rules[len(rules)//2], rules[-1]):
            domain = rule["condition"]["requestDomains"][0]
            for prefix in ("", "child."):
                try:
                    tab.goto(f"http://{prefix}{domain}:39811/")
                except Error as exc:
                    assert "ERR_BLOCKED_BY_CLIENT" in str(exc), str(exc).split(" at http")[0]
                else:
                    raise AssertionError("Expected a blocked navigation")
        print("OK: six blocked navigations across the bundled ruleset")
    finally:
        ctx.close()
