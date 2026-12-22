'use strict'
// Only the extension popup can query this isolated-world listener.
// Never transmit the page URL, DOM, address or request to the extension.
chrome.runtime.onMessage.addListener((message,sender,reply)=>{
 if(sender.id!==chrome.runtime.id||message!=='pulse-status')return
 let state='unknown'
 function receive(event){
  if(['limited','seen','waiting'].includes(event.detail))state=event.detail
 }
 window.addEventListener('pulse-guard-state',receive)
 window.dispatchEvent(new Event('pulse-guard-probe'))
 window.removeEventListener('pulse-guard-state',receive)
 reply({state,https:location.protocol==='https:',lookalike})
})

const brands={metamask:'metamask.io',phantom:'phantom.com',rabby:'rabby.io',trustwallet:'trustwallet.com',trezor:'trezor.io',ledger:'ledger.com'}
const host=location.hostname.toLowerCase().replace(/\.$/,'')
const label=host.replace(/[-.]/g,'')
const lookalike=Object.entries(brands).some(([brand,site])=>
 host!==site&&!host.endsWith('.'+site)&&label.includes(brand)&&
 /(?:wallet|claim|verify|seed|recover|connect|airdrop|support|secure|login|restore|update)/.test(label.replace(brand,'')))
if(lookalike){
 document.addEventListener('DOMContentLoaded',()=>{
  if(!document.body)return
  const banner=document.createElement('div')
  const box=banner.attachShadow({mode:'closed'})
  const alert=document.createElement('div')
  alert.setAttribute('role','alert')
  alert.style.cssText='all:initial;position:fixed;inset:0 0 auto;z-index:2147483647;display:flex;align-items:center;gap:12px;padding:12px 18px;font:600 14px/1.5 system-ui;color:#fff4d1;background:#521c27;box-shadow:0 4px 20px #0005'
  alert.textContent='Pulse Guard · Домен похож на подделку под кошелёк. Проверь адрес. Не вводи фразу восстановления и не подписывай запросы.'
  const close=document.createElement('button')
  close.textContent='Скрыть'
  close.style.cssText='margin-left:auto;border:1px solid #fff6;border-radius:8px;color:inherit;background:transparent;padding:6px;cursor:pointer'
  close.onclick=()=>banner.remove()
  alert.append(close)
  box.append(alert)
  document.body.prepend(banner)
 },{once:true})
}
