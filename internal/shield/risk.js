// Pure offline preflight. Never request an account, sign, simulate, or broadcast.
function pulseReview(input) {
 const result=(level,title,lines=[])=>({level,title,lines})
 const unknown=()=>result(1,'Не удалось определить действие',['Не подтверждай запрос, пока не понятны его последствия.'])
 const addr=v=>typeof v==='string'&&/^0x[0-9a-f]{40}$/i.test(v)?v:'не указан или неверен'
 const num=(v,bits=256)=>{
  if(typeof v==='number'&&!Number.isSafeInteger(v))throw Error()
  if(!['number','string'].includes(typeof v)||! /^(?:[0-9]{1,78}|0x[0-9a-f]{1,64})$/i.test(String(v)))throw Error()
  const n=BigInt(v)
  if(n<0n||n>=(1n<<BigInt(bits)))throw Error()
  return n
 }
 const amount=(n,bits=256)=>n===(1n<<BigInt(bits))-1n?'НЕОГРАНИЧЕННЫЙ ЛИМИТ':String(n)+' в минимальных единицах'
 const time=v=>{
  const n=num(v)
  if(n>253402300799n)return 'очень большой срок'
  return new Date(Number(n)*1000).toISOString()
 }
 const parse=s=>{
  if(typeof s!=='string')return s
  if(s.length>65536)throw Error()
  s=s.trim()
  if(/^0x[0-9a-f]+$/i.test(s))return {data:s}
  return JSON.parse(s)
 }
 try{
 let x=parse(input)
 if(!x||typeof x!=='object'||Array.isArray(x))return unknown()
 const method=x.method||''
 if(['eth_sign','personal_sign'].includes(method))return result(2,'Подпись сообщения',['Проверь назначение подписи и сайт. Pulse не определяет, где подпись будет использована.'])
 if(['wallet_signAuthorization','eth_signAuthorization'].includes(method))return result(2,'Делегирование прав аккаунта',['Код другого контракта может получить управление аккаунтом.'])
 if(method==='wallet_addEthereumChain')return result(2,'Добавление сети',['Новая сеть может направить запросы на чужой RPC-сервер. Проверь адрес узла и ID сети в кошельке.'])
 if(['wallet_requestPermissions','wallet_grantPermissions'].includes(method))return result(2,'Запрос прав кошелька',['Проверь, к каким аккаунтам и действиям запрашивается доступ.'])
 if(method==='wallet_sendCalls'){
  const group=x.params?.[0],calls=group?.calls
  if(!Array.isArray(calls)||!calls.length||calls.length>8)return result(2,'Пакет операций не разобран',['Отмени запрос и проверь каждое действие отдельно.'])
  const lines=['Сеть · '+(group.chainId==null?'не указана':num(group.chainId))]
  for(let i=0;i<calls.length;i++){
   const call=calls[i]
   const item=pulseReview({method:'eth_sendTransaction',params:[call]})
   lines.push((i+1)+'. '+item.title,...item.lines)
  }
  return result(2,'Пакет операций · '+calls.length,lines)
 }
 if(method.startsWith('eth_signTypedData')){
  const p=x.params
  x=parse(Array.isArray(p)?p.find(v=>typeof v==='object'||typeof v==='string'&&v.trim().startsWith('{')):null)
  if(!x)return unknown()
 }else if(['eth_sendTransaction','eth_signTransaction'].includes(method))x=x.params?.[0]
 if(!x||typeof x!=='object')return unknown()
 if(x.authorizationList!=null||x.type===4||x.type==='0x4')return result(2,'EIP-7702 · делегирование аккаунта',['Проверь все адреса и сеть. Делегирование может сохранить силу после операции.'])
 if(x.primaryType||x.message){
  const m=x.message||{},d=x.domain||{}
  const lines=['Контракт · '+addr(d.verifyingContract),'Сеть · '+(d.chainId==null?'не указана':num(d.chainId))]
  if(!/^Permit(?:Single|Batch|TransferFrom|BatchTransferFrom|WitnessTransferFrom|BatchWitnessTransferFrom)?$/.test(x.primaryType))return result(1,'Нераспознанная подпись EIP-712',lines)
  lines.push('Кому разрешено · '+addr(m.spender))
  if(m.owner)lines.push('Владелец · '+addr(m.owner))
  const batch=m.details??m.permitted
  const list=batch==null?[{token:d.verifyingContract,amount:m.value??m.amount}]:Array.isArray(batch)?batch:[batch]
  if(!list.length||list.length>32)return result(2,'Permit · неизвестное число разрешений',lines)
  for(const entry of list){
    const bits=m.details!=null?160:256
    lines.push('Токен · '+addr(entry.token),'Лимит · '+(entry.amount==null?'неизвестен':amount(num(entry.amount,bits),bits)))
    if(entry.expiration!=null)lines.push('Разрешение до · '+time(entry.expiration))
  }
  if(m.allowed===true)lines.push('Разрешено списание без указанного лимита')
  const expiry=m.sigDeadline??m.deadline??m.expiry
  lines.push('Срок подписи · '+(expiry==null?'не указан':time(expiry)))
  return result(2,batch!=null?'Permit2 · право списания':'Permit · право списания',lines)
 }
 const lines=['Контракт или получатель · '+addr(x.to)]
 if(x.chainId!=null)lines.push('Сеть · '+num(x.chainId))
 const value=num(x.value??0)
 if(value>0n)lines.push('Перевод нативной монеты · '+value+' wei')
 const data=x.data??x.input??'0x'
 if(data==='0x')return value?result(2,'Перевод средств',lines):unknown()
 if(typeof data!=='string'||data.length>65536||!/^0x[0-9a-f]{8}(?:[0-9a-f]{64})*$/i.test(data))return unknown()
 const fn=data.slice(2,10).toLowerCase()
 const args=data.slice(10).match(/.{64}/g)||[]
 const word=i=>num('0x'+args[i])
 const address=i=>{if(!/^0{24}/.test(args[i]))throw Error();return '0x'+args[i].slice(24)}
 if(fn==='a22cb465'&&args.length===2&&word(1)<=1n){
  const on=word(1)===1n
  lines.push('Оператор · '+address(0))
  return result(on||value?2:1,on?'setApprovalForAll · доступ ко всей коллекции NFT':'Запрос на отзыв прав оператора',lines)
 }
 if(['095ea7b3','39509351','a9059cbb'].includes(fn)&&args.length===2){
  const transfer=fn==='a9059cbb'
  lines.push((transfer?'Получатель':'Кому разрешено')+' · '+address(0),'Значение · '+amount(word(1)))
  if(fn==='095ea7b3')lines.push('Для ERC-721 значение может быть ID отдельного NFT, в том числе 0.')
  return result(2,transfer?'transfer · перевод токенов':fn==='39509351'?'increaseAllowance · повышение лимита':'approve · разрешение на распоряжение активом',lines)
 }
 if(['23b872dd','42842e0e'].includes(fn)&&args.length===3){
   lines.push('От · '+address(0),'Получатель · '+address(1),'Сумма или ID · '+word(2))
   return result(2,'Перевод от имени владельца',lines)
 }
 if(fn==='87517c45'&&args.length===4){
   lines.push('Токен · '+address(0),'Кому разрешено · '+address(1),'Лимит · '+amount(num('0x'+args[2],160),160),'Разрешение до · '+time(word(3)))
   return result(2,'Permit2 · approve',lines)
 }
 return result(value?2:1,'Неизвестный вызов контракта',['Метод · 0x'+fn,...lines])
 }catch{return unknown()}
}
