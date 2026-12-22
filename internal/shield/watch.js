// MAIN world. A page may evade or imitate a warning. Never ask a wallet for
// accounts, keys or permissions. No payloads or responses leave the call.
const guarded=new Set(['eth_sign','personal_sign','eth_sendTransaction','eth_signTransaction','eth_signAuthorization','wallet_signAuthorization','wallet_sendCalls','eth_sendRawTransaction','eth_sendUserOperation','wallet_grantPermissions','wallet_requestPermissions','wallet_addEthereumChain'])
const warn=window.confirm.bind(window)
const apply=Reflect.apply
const wrapped=new WeakSet()
const locked=new WeakSet()
const locationName=location.origin
let active=false,limited=false
function rejection(reason){
 const error=new Error('Pulse Guard · '+reason)
 error.code=4001
 return error
}
function unsafeContext(){
 if(location.protocol!=='https:'||window.origin==='null')return true
 try{
  return window.top!==window && (window.top.location.origin!==locationName ||
   Array.from(location.ancestorOrigins||[]).some(origin=>origin!==locationName))
 }catch{return true}
}
function attach(provider){
 if(!provider||locked.has(provider))return
 try{
  const request=provider.request
  if(typeof request!=='function')return
  if(wrapped.has(request)){active=true;return}
  const checked=async function(payload){
   const method=payload?.method
   if(typeof method==='string'&&(guarded.has(method)||method.startsWith('eth_signTypedData'))){
    if(unsafeContext())throw rejection('Запрос заблокирован. Открой сайт напрямую по HTTPS.')
    if(method==='eth_sign')throw rejection('Непрозрачная подпись eth_sign заблокирована.')
    const review=pulseReview(payload)
    const lines=review.lines.length>9?[...review.lines.slice(0,8),'Виден только фрагмент пакета. Отмени и проверь полностью.']:review.lines
    if(!warn(['Pulse Guard · '+locationName,method.slice(0,48).replace(/[^a-zA-Z0-9_]/g,'?'),review.title,...lines,'','Передать этот запрос кошельку? При сомнении нажми «Отмена». В кошельке повторно проверь все данные.'].join('\n'))){
     throw rejection('Запрос отменён')
    }
   }
   return apply(request,provider,arguments)
  }
  wrapped.add(checked)
  provider.request=checked
  if(provider.request===checked)active=true
  else {locked.add(provider);limited=true}
 }catch{
  if(typeof provider==='object'||typeof provider==='function')locked.add(provider)
  limited=true
 }
}
function discover(){
 try{
  const p=window.ethereum
  attach(p)
  if(Array.isArray(p?.providers)){
   for(let i=0;i<Math.min(p.providers.length,32);i++)attach(p.providers[i])
  }
 }catch{limited=true}
}
// Listen passively. Do not broadcast a provider discovery request.
window.addEventListener('eip6963:announceProvider',event=>attach(event.detail?.provider),true)
for(const name of ['ethereum#initialized','pageshow','focus','pointerdown'])window.addEventListener(name,discover,true)
discover()
for(const ms of [0,100,500,2000,5000,15000])window.setTimeout(discover,ms)
// Diagnostic only. Page events are untrusted and never authorize a request.
window.addEventListener('pulse-guard-probe',()=>{
 discover()
 window.dispatchEvent(new CustomEvent('pulse-guard-state',{detail:limited?'limited':active?'seen':'waiting'}))
})
