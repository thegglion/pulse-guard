"""Build the bundled offline list from a reviewed MetaMask commit. No website visits."""
import gzip
import json
from pathlib import Path
import re
import urllib.request

COMMIT = '9f9ce7be1534bddfb6d4d0792cf93008c05c64f0'
BASE = 'https://raw.githubusercontent.com/MetaMask/eth-phishing-detect/' + COMMIT + '/'
HERE = Path(__file__).parent
label = r'[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?'
domain = re.compile(rf'(?:{label}\.)+{label}')

def fetch(path):
    with urllib.request.urlopen(BASE + path, timeout=30) as response:
        return response.read(16 * 1024 * 1024)

config = json.loads(fetch('src/config.json'))
license_text = fetch('LICENSE').decode('utf8')
protected = set(config['whitelist']) | set(config['fuzzylist']) | {
    'github.com', 'google.com', 'github.io', 'pages.dev', 'vercel.app', 'netlify.app',
    'workers.dev', 'cloudfront.net', 'com.au', 'co.uk', 'com.br', 'co.jp',
    'web.app', 'blogspot.com', 'firebaseapp.com', 'notion.site', 't.me', 'discord.com',
    'metamask.io', 'phantom.com', 'rabby.io', 'trustwallet.com', 'ledger.com', 'trezor.io',
    'solflare.com', 'okx.com', 'coinbase.com', 'uniswap.org', 'opensea.io'
}
domains = sorted({d for d in config['blacklist'] if len(d) <= 253 and domain.fullmatch(d)
                  and not d.split('.')[-1].isdigit() and d not in protected
                  and not any(p.endswith('.'+d) for p in protected)})
if not 10000 < len(domains) <= 400000:
    raise ValueError('review input list before publishing')
print(len(domains))
data = ('\n'.join(domains)+'\n').encode('ascii')
(HERE/'domains.gz').write_bytes(gzip.compress(data, mtime=0))
(HERE/'NOTICE.txt').write_text('Web3 domain data · MetaMask/eth-phishing-detect\nhttps://github.com/MetaMask/eth-phishing-detect/tree/'+COMMIT+'\nFiltered domain snapshot · 2026-12-22\n\n'+'\n'.join(line.rstrip() for line in license_text.splitlines()).rstrip()+'\n', encoding='utf8')
