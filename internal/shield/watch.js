// Run only after an explicit click on the active tab. Navigation removes the check.
// The page can bypass or imitate this warning. The wallet remains authoritative.
const provider=window.ethereum
if(!provider||typeof provider.request!=='function')return 'missing'
if(provider.request.pulseWarning===true)return 'active'
const request=provider.request
const guarded=new Set(['eth_sign','personal_sign','eth_sendTransaction','eth_signTransaction','eth_signAuthorization','wallet_signAuthorization','wallet_sendCalls'])
const warn=window.confirm.bind(window)
const checked=async function(payload){
 const method=payload?.method
 if(typeof method==='string'&&(guarded.has(method)||method.startsWith('eth_signTypedData'))){
  const review=pulseReview(payload)
  const lines=review.lines.length>9?[...review.lines.slice(0,8),'Показана только часть пакета. Отмени и проверь полностью.']:review.lines
  if(!warn(['Pulse Guard · '+location.origin,review.title,...lines,'','Передать этот запрос кошельку? При сомнении нажми «Отмена». В кошельке повторно проверь все данные.'].join('\n'))){
   const error=new Error('Запрос отменён в Pulse Guard')
   error.code=4001
   throw error
  }
 }
 return Reflect.apply(request,provider,arguments)
}
checked.pulseWarning=true
try{provider.request=checked}catch{return 'locked'}
return provider.request===checked?'active':'locked'
