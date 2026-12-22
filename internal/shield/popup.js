'use strict'
document.getElementById('version').textContent='v'+chrome.runtime.getManifest().version
function show(id,text,tone=''){
 const el=document.getElementById(id)
 el.textContent=text
 el.closest('section').className=tone
}
async function inspectRules(){
 try{
  const ids=await chrome.declarativeNetRequest.getEnabledRulesets()
  if(ids.includes('phishing'))return show('filter','Включён · локальные правила Web3','ok')
 }catch{}
 show('filter','Работа фильтра не подтверждена. Проверь расширение в браузере.','warn')
}
async function inspectTab(){
 try{
  const [tab]=await chrome.tabs.query({active:true,currentWindow:true})
  const {state,https,lookalike}=await chrome.tabs.sendMessage(tab.id,'pulse-status',{frameId:0})
  if(lookalike)show('tab','Домен похож на подделку под кошелёк.','warn')
  else if(!https)show('tab','HTTP · перехваченные запросы подписи блокируются.','warn')
  else show('tab','Модуль вкладки загружен','ok')
  if(state==='seen')return show('wallet','Обнаружен совместимый EVM-провайдер. Проверка запускается автоматически.')
  if(state==='waiting')return show('wallet','Провайдер пока не найден. Включать вручную не нужно.')
  show('wallet','Проверка ограничена. Разбери запрос вручную в Pulse.','warn')
 }catch{
  show('tab','Нет доступа. Обнови страницу и проверь доступ расширения к сайту.','warn')
  show('wallet','Проверка не подтверждена. На служебных страницах она недоступна.')
 }
}
inspectRules()
inspectTab()
