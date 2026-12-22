'use strict'
const statusLine=document.getElementById('status')
document.querySelector('button').onclick=async()=>{
 statusLine.textContent='Проверяю…'
 try{
  const [tab]=await chrome.tabs.query({active:true,currentWindow:true})
  if(!tab.url?.startsWith('https://'))throw Error()
  const [report]=await chrome.scripting.executeScript({target:{tabId:tab.id},world:'MAIN',files:['watch.js']})
  statusLine.textContent=report.result==='active'?'Проверка подключена к текущему провайдеру до перезагрузки. Сверяй детали в кошельке.':report.result==='missing'?'Провайдер window.ethereum не найден.':'Подключение не подтверждено. Используй ручную проверку в Pulse.'
 }catch{statusLine.textContent='Нужна открытая HTTPS-страница с кошельком и доступ к этой вкладке.'}
}
