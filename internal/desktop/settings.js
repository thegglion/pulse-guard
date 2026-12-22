'use strict'
window.PulseSettings=(()=>{
 const by=id=>document.getElementById(id)
 let win=false,request,latest,locked=false,seq=0
 const css=document.createElement('style')
 css.textContent=`
 .pgCards{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(310px,100%),1fr));gap:14px;margin-bottom:16px}
 .pgCard{border:1px solid #aebffd33;box-shadow:inset 0 1px #fff1;background:linear-gradient(115deg,#7ec6fa13,#23294d33);padding:19px;border-radius:17px;display:flex;flex-direction:column;gap:12px;min-width:0}
 .pgCard h2{font-size:17px;margin:0;letter-spacing:-.3px}.pgTitle,.pgBtns,.pgBanner{display:flex;align-items:center;gap:9px;flex-wrap:wrap}.pgTitle{justify-content:space-between}
 .pgChip{font-size:12px;padding:4px 9px;border-radius:8px;background:#a5acdd22;color:#e3e7ff}.pgChip.active{color:#7ef4d4;background:#52efd91a}
 .pgCard p,.pgCard small{color:var(--sub,#bfcae8);font-size:13px;margin:0;line-height:1.55}.pgBtns{margin-top:auto}
 .pgBanner{border:1px solid #70e7d850;background:#153447f5;color:#e9fff8;padding:12px 16px;border-radius:15px;margin:0 0 16px}
 .pgBanner strong{margin-right:auto}.pgCard [hidden],.pgBanner[hidden],.pgBanner [hidden],#pgMsg[hidden]{display:none!important}
 .pgCards button,.pgBanner button{min-height:34px;padding:7px 12px;border-radius:10px;font-size:13px;font-weight:600;background:#ffffff0b;border:1px solid #a8cffa42;color:inherit}
 .pgCards button.primary,.pgBanner button.primary,#suite .pgCards button.primary{background:#80eddc;color:#102537;border:1px solid #9bf7e5}
 .pgCards button:hover,.pgBanner button:hover{border-color:#82ebdc;filter:brightness(1.09)}
 .pgCards button:disabled,.pgBanner button:disabled{opacity:.55}
 .pgCards .pgOpt,#suite .pgCards label{display:flex;align-items:center;gap:9px;font-size:13px;font-weight:500;cursor:pointer;margin:0}
 .pgCards .pgOpt input{appearance:none;flex:none;margin:0;border-radius:16px;width:34px;height:20px;padding:2px;box-sizing:border-box;border:1px solid #9caacf;background:#111429a1;cursor:pointer}
 .pgOpt input:before{content:'';display:block;width:14px;height:14px;border-radius:50%;background:#c9cde2}
 .pgOpt input:checked{background:#70e8d1;border-color:#70e8d1}.pgOpt input:checked:before{transform:translateX(14px);background:#153348}
 #pgMsg{margin:0 0 14px;padding:10px 14px;background:#83edde12;color:#99f5e8;overflow-wrap:anywhere;border-radius:10px}#pgMsg.bad{color:#ffd2a2;background:#eba37211}
 .pgCards input:disabled{opacity:.55}
 @media(forced-colors:active){.pgOpt input{appearance:auto!important}.pgOpt input:before{display:none!important}}
 `
 document.head.append(css)
 const opt=(id,text)=>`<label class="pgOpt"><input type="checkbox" role="switch" id="${id}" disabled>${text}</label>`
 function html(){
 return `<div id="pgMsg" role="status" hidden></div><div class="pgCards" id="pgCards">
 <div class="pgCard"><div class="pgTitle"><h2>Codex</h2><span class="pgChip" id="pgStatus">Проверка…</span></div>
 <p id="pgDesc">Проверяем профиль</p>
 <div class="pgBtns"><button type="button" class="primary" id="pgConnect" disabled>Подключить Codex</button><button type="button" id="pgRemove" hidden>Отключить</button></div></div>
 <div class="pgCard"><div class="pgTitle"><h2>Обновления</h2><span class="pgChip" id="pgVer">Pulse</span></div>
 ${opt('pgAuto','Проверять автоматически')}
 <p id="pgResult" aria-live="polite">Проверка через GitHub каждые 30 минут</p>
 <div class="pgBtns"><button type="button" id="pgCheck">Проверить обновления</button><button type="button" class="primary" id="pgDownload" hidden>Скачать</button></div></div>
 ${win?`<div class="pgCard"><div class="pgTitle"><h2>Уведомления</h2></div>
 ${opt('pgNotify','Уведомления Pulse в Windows')}${opt('pgGuard','Предупреждения Pulse Guard')}
 <small>При отключении события останутся в журнале Pulse.</small></div>`:''}</div>`
 }
 function message(text,error=false){
 const el=by('pgMsg');if(!el)return
 el.hidden=!text;el.textContent=text;el.classList.toggle('bad',error)
 }
 function display(data){
 latest=data
 const {Update:u,Prefs:p,Connection:c}=data
 const banner=by('pgBanner')
 banner.hidden=!u.URL||p.Dismissed===u.Latest||p.ManualOnly
 by('pgNew').textContent='Доступна новая версия Pulse '+u.Latest
 if(!by('pgCards'))return
 by('pgVer').textContent='v'+data.Version
 by('pgAuto').checked=!p.ManualOnly
 by('pgAuto').disabled=locked
 if(win){
 by('pgNotify').checked=!p.Muted;by('pgNotify').disabled=locked
 by('pgGuard').checked=!p.GuardMuted;by('pgGuard').disabled=locked||p.Muted
 }
 if(c){
 by('pgStatus').classList.toggle('active',c.Connected)
 by('pgStatus').textContent=c.Connected?'Подключён':c.Available?'Не подключён':'Требуется проверка'
 by('pgDesc').textContent=c.Message
 by('pgConnect').textContent=c.Connected?'Проверить связь':c.Available?'Подключить Codex':'Проверить'
 by('pgConnect').disabled=locked
 by('pgRemove').hidden=!c.Managed
 }
 const when=u.Checked?new Date(u.Checked*1000).toLocaleTimeString([],{hour:'2-digit',minute:'2-digit'}):''
 by('pgCheck').disabled=locked||u.Checking
 by('pgCheck').textContent=u.Checking?'Проверяем…':'Проверить обновления'
 by('pgResult').textContent=u.Checking?'Проверяем GitHub…':u.Problem||(u.URL?'Доступна версия '+u.Latest:u.Checked?'Версия актуальна · '+when:p.ManualOnly?'Только по запросу':'Через GitHub каждые 30 минут')
 by('pgDownload').hidden=!u.URL
 by('pgDownload').textContent='Скачать '+u.Latest
 }
 async function refresh(full){
 if(locked)return
 const id=++seq
 try{const d=await request('control'+(full?'':'?brief=1'));if(id===seq)display(d)}
 catch(e){if(full)message(e.message,true)}
 }
 async function submit(Action,On){
 if(locked)return
 locked=true;++seq
 const controls=[...document.querySelectorAll('#pgCards button,#pgCards input,#pgBanner button')]
 controls.forEach(b=>b.disabled=true)
 message(Action==='connect'?'Проверяем MCP и подключаем Codex…':'')
 if(Action==='check'&&by('pgResult'))by('pgResult').textContent='Проверяем GitHub…'
 let d
 try{d=await request('control',{Action,On});message(d.Notice)}
 catch(e){message(e.message,true)}
 finally{locked=false;controls.forEach(b=>b.disabled=false);if(d)display(d);if(!d||!d.Connection)await refresh(true)}
 }
 function download(){
 if(!latest?.Update.URL)return
 if(win){request('download',{}).then(()=>message('Загрузка открыта в браузере. Для замены файла заверши Pulse через трей.')).catch(e=>message(e.message,true))}
 else{const a=document.createElement('a');a.href=latest.Update.URL;a.rel='noopener noreferrer';a.target='_blank';a.click()}
 }
 function bind(){
 by('pgConnect').onclick=()=>{const c=latest?.Connection;if(!c?.Available)return refresh(true);submit(c.Connected?'test':'connect')}
 by('pgRemove').onclick=()=>submit('disconnect')
 by('pgAuto').onchange=e=>submit('automatic',e.target.checked)
 if(win){
 by('pgNotify').onchange=e=>submit('sound',e.target.checked)
 by('pgGuard').onchange=e=>submit('guard',e.target.checked)
 }
 by('pgCheck').onclick=()=>submit('check')
 by('pgDownload').onclick=download
 refresh(true)
 }
 function start(api,windows){
 win=windows;request=api
 const el=document.createElement('div')
 el.id='pgBanner';el.hidden=true;el.className='pgBanner';el.setAttribute('role','status')
 el.innerHTML='<strong id="pgNew"></strong><button class="primary" id="pgGet">Скачать обновление</button><button id="pgLater">Пропустить эту версию</button>'
 document.querySelector('main header').after(el)
 by('pgGet').onclick=download;by('pgLater').onclick=()=>submit('dismiss')
 const tick=()=>{if(!document.hidden)refresh(!!by('pgCards')&&!by('pgCards').closest('[hidden]'))}
 refresh(false);setInterval(tick,20000);document.addEventListener('visibilitychange',tick)
 }
 return {start,html,bind,refresh}
})()
