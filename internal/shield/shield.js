;
window.PulseShield=(()=>{
 const $=id=>document.getElementById(id)
 let api,root,win,scanTimer,last,lastPaused,solutions,sequence=0
 const css=document.createElement('style')
 css.textContent=`
 body{isolation:isolate}
 #pgSky{position:fixed;inset:0;pointer-events:none;z-index:-1;overflow:hidden;background:linear-gradient(180deg,#0d103320,#070a1c24)}
 #pgSky svg{position:absolute;top:-30px;left:-32%;width:164%;height:clamp(170px,31vh,365px);animation:pgWave 10s -4s ease-in-out infinite alternate;opacity:.76}
 #pgSky svg+svg{top:auto;bottom:-4%;opacity:.42;animation:pgWave 14s -8s ease-in-out infinite alternate-reverse;rotate:180deg}
 @keyframes pgWave{from{transform:translate(-14%,-6%) scaleY(.88)}to{transform:translate(15%,8%) scaleY(1.13)}}
 #pgSky:before,#pgSky:after{content:'';position:absolute;inset:-14% -28% 42%;background:radial-gradient(ellipse at 38% 30%,#974bff87,transparent 42%),radial-gradient(ellipse at 73% 10%,#24eaff74,transparent 40%);animation:pgDrift 8s -4s ease-in-out infinite alternate}
 #pgSky:after{inset:50% -25% -16%;background:radial-gradient(ellipse at 25% 80%,#306cff2b,transparent 42%),radial-gradient(ellipse at 77% 97%,#ec4d991e,transparent 34%);animation:pgDrift 11s -12s ease-in-out infinite alternate-reverse}
 @keyframes pgDrift{from{transform:translate(-9%,-4%) rotate(-7deg);opacity:.5}to{transform:translate(12%,7%) rotate(9deg);opacity:1}}
 @keyframes pgIn{from{opacity:0;transform:translateY(9px)}to{opacity:1;transform:none}}
 @keyframes pgBreath{50%{box-shadow:0 0 0 8px #61faca00,0 0 16px #68eaff33}}
 @keyframes pgOrbit{to{transform:rotate(360deg)}}
 @keyframes pgTrace{from{stroke-dashoffset:76}to{stroke-dashoffset:0}}
 html:not(.pgStill) button:active:not(:disabled){transform:scale(.97)}
 html:not(.pgStill) button{transition:background-color .18s,border-color .18s,box-shadow .18s,transform .15s}
 .pgEnter,dialog[open],#toast.on,#pgBanner:not([hidden]),#webPulse details[open]>div{animation:pgIn .32s cubic-bezier(.16,.88,.26,1)}
 #nav .on svg{stroke-dasharray:76;animation:pgTrace .48s ease-out}
 .led{animation:pgBreath 3.8s ease-in-out infinite;box-shadow:0 0 0 1px #61faca40}
 #webPulse{position:relative;overflow:hidden;border:1px solid #90def839;padding:20px 22px;background:linear-gradient(112deg,#18334dce,#25254ddd 62%,#31264bcc);border-radius:20px;margin:0 0 16px;font-size:14px;min-width:0;color:#eaf1ff}
 #webPulse[hidden],#webPulse [hidden]{display:none!important}
 #webPulse h2{color:#f4f9ff;letter-spacing:-.4px;margin:0;font-size:19px}
 #webPulse small,#webPulse p{font-size:13px;line-height:1.55;color:#c2d1ed;margin:3px 0}
 .wpTop,.wpActions,.wpSearch,.wpStats,.wpCell{display:flex;align-items:center;gap:12px;flex-wrap:wrap}
 .wpTop{gap:14px}
 .wpGlyph{width:48px;height:48px;display:grid;place-items:center;position:relative;background:radial-gradient(#62f7d823,transparent);border-radius:50%;border:1px solid #63f4d848}
 .wpGlyph:after{content:'';position:absolute;inset:-1px;border-radius:50%;border-top:2px solid #7dfce6;border-right:2px solid transparent;animation:pgOrbit 9s linear infinite}
 .wpBusy .wpGlyph:after{animation-duration:1s}
 .wpTop>button{margin-left:auto}
 #webPulse button{cursor:pointer;border:1px solid #99b4e244;border-radius:11px;padding:8px 13px;background:#d2edff0a;font-family:inherit;font-size:13px;font-weight:600;line-height:1.35;color:#e1efff;min-height:36px}
 #webPulse button.primary{background:#80eddc;color:#142942;border-color:#96f3e7}
 #webPulse button:hover{border-color:#86f8e4;box-shadow:0 3px 18px #3cf9de16}
 #webPulse button:disabled{opacity:.55;cursor:default}
 #webPulse .wpStats{gap:0;display:grid;grid-template-columns:repeat(4,minmax(0,1fr));margin:16px 0;padding:14px 0;border-block:1px solid #ccdeff22}
 .wpStats>div{border-right:1px solid #ccdeff22;padding:0 16px}
 .wpStats>div:first-child{padding-left:0}.wpStats>div:last-child{border:0}
 .wpStats b{font-size:22px;display:block;font-weight:620;letter-spacing:-.5px}
 .wpActions{gap:8px}
 #webPulse .wpActions button[aria-expanded=true]{background:#71ffdb15;color:#90ffea;border-color:#70edd966}
 #webPulse .wpBox{margin-top:14px;border-radius:14px;background:#10152b73;padding:14px 16px;border:1px solid #bed3ff24}
 #webPulse .wpBox>div+div,#webPulse li+li{margin-top:8px}
 #webPulse .wpCell{border-bottom:1px solid #ccdeff17;align-items:start;gap:5px;padding:10px 0;overflow-wrap:anywhere;display:block}
 #webPulse .wpCell:last-child{border:0}
 #webPulse .wpCell small{display:block}
 #webPulse :is(.wpHot,.wpHot p){color:#ffb6b2}
 #webPulse :is(.wpWarn,.wpWarn p){color:#ffda90}
 #webPulse :is(.wpCool,.wpCool p){color:#81fbe4}
 #webPulse code{color:#b9dafb;font-size:12px;overflow-wrap:anywhere;user-select:all}
 #webPulse .wpSearch{margin-top:12px;gap:8px}
 #webPulse input{min-width:120px;flex:1;background:#0d1426a8;border:1px solid #b0cdf23b;border-radius:10px;color:#fff;padding:10px;font-size:14px}
 #webPulse input::placeholder{color:#b3bada}
 #webPulse details{margin-top:10px}
 #webPulse summary{cursor:pointer;color:#afdefd}
 #webPulse ul,#webPulse ol{padding-left:20px;margin:10px 0;color:#d4def2;font-size:13px}
 #webPulse .wpConnect{margin-top:14px;display:flex;align-items:center;gap:12px;flex-wrap:wrap}
 #webPulse .wpConnect div{flex:1;min-width:195px}
 #webPulse .wpConnect small{display:block}
 #wpBrowser{background:#161b39;color:#fff;border:1px solid #99b4e244;padding:8px 10px;border-radius:10px;font:inherit}
 #webPulse .wpProfile small,#wpIntegrity{display:block}
 #webPulse .wpProfile{margin:5px 0;overflow-wrap:anywhere}
 #webPulse .wpProfile b{font-size:14px;letter-spacing:-.15px}
 #webPulse .wpProfile b:before{content:'';display:inline-block;width:7px;height:7px;border-radius:99px;background:currentColor;margin:0 6px 1px 0}
 #webPulse .wpCell details{margin-top:5px}
 #webPulse .wpCell details[open],#wpRepairBox[open]{background:#090f2477;border-radius:12px;padding:12px}
 #webPulse .wpCell details[open] p{margin:8px 0}
 #webPulse .wpCell details>button{margin-top:10px}
 #webPulse #wpAll{min-width:auto;width:16px;height:16px;accent-color:#74eed7;vertical-align:middle}
 #webPulse #wpFeedback{margin:12px 0;padding:12px;background:#0b1738b8;border:1px solid #80d5ff3b;border-radius:10px;overflow-wrap:anywhere}
 #webPulse .wpSearch code{user-select:all;flex:1;min-width:145px}
 #webPulse .wpConnect{padding-top:12px;border-top:1px solid #ccdeff22}
 #wpList{max-height:332px;overflow:auto;scrollbar-gutter:stable}
 #wpURLResult,#wpRisk{overflow-wrap:anywhere}
 #wpTx{display:block;width:100%;margin:12px 0;padding:12px;border-radius:12px;background:#0d1426a8;color:#eef6ff;font:13px/1.5 monospace;border:1px solid #b0cdf23b;resize:vertical;min-height:74px;max-height:210px}
 #wpRisk{white-space:pre-line;font:14px/1.6 system-ui;padding:13px;border-radius:12px;background:#12142d;border:1px solid #fff2;user-select:text;max-height:265px;overflow:auto}
 .pgPause #pgSky svg,.pgPause #pgSky:before,.pgPause #pgSky:after,.pgPause .led,.pgPause .wpGlyph:after{animation-play-state:paused}
 .pgStill #pgSky,.pgStill .wpGlyph:after{display:none}
 .pgStill *,.pgStill *:before,.pgStill *:after{animation:none!important;transition:none!important}
 @media(prefers-reduced-motion:reduce){*,*:before,*:after{animation:none!important;transition:none!important}#pgSky{display:none}html:not(.pgStill) button:active:not(:disabled){transform:none}}
 @media(max-width:740px){#webPulse{padding:16px}.wpTop>button{margin-left:0}#webPulse .wpStats{grid-template-columns:1fr 1fr;gap:12px}.wpStats>div{padding:0;border:0}}
 `
 document.head.append(css)
 const panel=`
 <div class="wpTop"><div class="wpGlyph"><svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="#88ffec" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M12 2 3.5 5.5V12q1 7 8.5 10 7.5-3 8.5-10V5.5Z"/><path d="m8 12 3 3 5-6"/></svg></div>
 <div><h2>Защита браузера</h2><small id="wpTime" role="status">Проверяю расширения…</small></div>
 <button type="button" class="primary" id="wpRun">Проверить сейчас</button></div>
 <div class="wpStats">
 <div><small>Проверено версий</small><b id="wpN">—</b></div>
 <div><small>Опасные совпадения</small><b id="wpH">—</b></div>
 <div><small>Требуют проверки</small><b id="wpR">—</b></div>
 <div><small>Пропуски</small><b id="wpS">—</b></div></div>
 <div class="wpActions"><button type="button" id="wpSolutions" data-w="report" aria-expanded="false">Решения</button><button type="button" data-w="sites" aria-expanded="false">Проверить ссылку</button><button type="button" data-w="sign" aria-expanded="false">Проверить подпись</button><button type="button" data-w="help" aria-expanded="false">Что защищено</button></div>
 <div class="wpConnect"><div><b>Pulse Guard для браузера</b><div id="wpProfiles" aria-live="polite"></div><small class="wpCool" id="wpIntegrity" hidden>Файлы готовы · установка в профиле не подтверждена</small></div>
 <select id="wpBrowser" aria-label="Браузер для подключения" hidden></select>
 <button type="button" class="primary" data-w="block" aria-controls="wp-block" aria-expanded="false" id="wpExport">Подключить браузер</button></div>
 <details id="wpRepairBox" hidden><summary class="wpHot">Восстановить файлы Pulse Guard</summary>
 <p>Отключи расширение. Pulse сохранит существующую папку рядом в «Pulse Browser Backup» и создаст проверенную копию. Сторонние расширения и настройки браузера останутся без изменений.</p>
 <button type="button" id="wpRepair">Восстановить из Pulse</button></details>
 <div id="wpFeedback" role="status" hidden></div>
 <div id="wpProblem" role="alert" class="wpWarn"></div>
 <div class="wpBox" id="wp-report" hidden>
 <div class="wpActions"><b>Что требует внимания</b><label><input id="wpAll" type="checkbox"> Все расширения</label><button type="button" id="wpRecheck">Перепроверить</button></div>
 <p id="wpCountInfo"></p>
 <div id="wpList"></div>
 <p class="wpWarn" id="wpTip" hidden>Если найдено опасное совпадение, не подписывай операции. Отключи расширение в браузере и проверь кошелёк с доверенного устройства.</p></div>
 <div class="wpBox" id="wp-sites" hidden><b>Проверка без открытия сайта</b><p>Проверяется только домен. Путь и параметры не сохраняются. Не вставляй ключи и фразы восстановления.</p>
 <div class="wpSearch"><input id="wpURL" placeholder="Например, https://example.org" autocomplete="off" spellcheck="false" maxlength="4096" aria-label="Ссылка на сайт"><button type="button" id="wpTest" class="primary">Проверить</button></div>
 <p id="wpURLResult" role="status"></p></div>
 <div class="wpBox" id="wp-sign" hidden>
 <b>Проверка перед подписью · EVM</b>
 <p>Вставь JSON запроса, данные EIP-712 или поле data (0x…). Проверка проходит только в этом окне. Не вставляй ключи, seed-фразу или готовую подпись.</p>
 <textarea rows="3" maxlength="65536" id="wpTx" aria-label="Данные запроса кошелька" spellcheck="false" autocomplete="off" placeholder="JSON запроса или 0x…"></textarea>
 <div class="wpActions"><button type="button" class="primary" id="wpReview">Разобрать запрос</button><button type="button" id="wpReset">Очистить</button></div>
 <div id="wpRisk" role="status" hidden></div>
 <p>Название метода не подтверждает поведение контракта. Pulse не симулирует транзакции. Всегда сверяй сеть, адреса и сумму в самом кошельке.</p>
 </div>
 <div class="wpBox" id="wp-block" hidden>
 <b id="wpConnectStatus" role="status">Готовлю расширение…</b>
 <div class="wpSearch"><code id="wpPath"></code><button type="button" id="wpCopy" hidden>Скопировать путь</button></div>
 <ol><li>В выбранном профиле открой управление расширениями. Для Chrome это <code>chrome://extensions</code>, Edge — <code>edge://extensions</code>, Brave — <code>brave://extensions</code>.</li>
 <li>Если локальная установка разрешена, включи режим разработчика, нажми «Загрузить распакованное расширение» и выбери папку выше. Не перемещай её после установки.</li>
 <li>Разреши доступ на всех сайтах, обнови уже открытые вкладки и проверь статус через значок Pulse Guard. После проверки отключи старые Pulse Sign и Pulse Web, если они были установлены.</li></ol>
 <p>Один раз для каждого профиля. Расширение запускает проверку на доступных HTTP и HTTPS страницах даже при закрытом Pulse. Данные не отправляются в Pulse. Включение подтверждает сам браузер.</p>
 <details><summary>Покрытие и Firefox</summary><p id="wpCount"></p>
 <p>Для Firefox с uBlock Origin можно импортировать <code>domains.txt</code> из этой папки в «Мои фильтры». Это только список блокировки.</p></details></div>
 <div class="wpBox" id="wp-help" hidden>
 <div><b class="wpCool">Наблюдение в Pulse</b><p id="wpRules"></p><p>Guard замечает прямой запуск командных процессов браузером, изменения автозапуска, сетевую активность и нагрузку в простое. Короткие запуски между замерами могут быть пропущены.</p></div>
 <div><b class="wpCool">Системная защита</b><p id="wpOS"></p></div>
 <div><b class="wpWarn">Требует подключения</b><p>Браузерный фильтр блокирует запросы к доменам из снимка MetaMask. Совместимые запросы EVM проверяются автоматически. Для перехваченных подписей блокируются HTTP, чужие фреймы и eth_sign. Сайт может обойти предупреждение. Другие кошельки и новые атаки могут остаться без проверки.</p></div>
 <div><b class="wpWarn">Вне контроля Pulse</b><p>Раздел «Проверить подпись» разбирает запросы approve, Permit, Permit2 и права NFT. Guard не видит экран кошелька, не отзывает права и не отменяет переводы. Обновляй браузер, сверяй сеть, адрес получателя, лимит и получателя разрешения. Никогда не вводи фразу восстановления на сайте.</p></div>
 </div>`
 function clearReview(){
 $('wpTx').value='';$('wpRisk').textContent='';$('wpRisk').hidden=true
 }
 function enter(el){
 if(!el)return
 el.classList.remove('pgEnter')
 requestAnimationFrame(()=>el.classList.add('pgEnter'))
 }
 function select(id){
 for(const b of root.querySelectorAll('[data-w]')){
 const open=b.dataset.w===id
 b.setAttribute('aria-expanded',String(open))
 const box=$('wp-'+b.dataset.w)
 box.hidden=!open
 if(open)enter(box)
 }
 $('wpExport').textContent=id==='block'?'Свернуть':$('wpExport').dataset.label||'Подключить браузер'
 if(id==='sites')$('wpURL').focus()
 if(id!=='sign')clearReview()
 }
 function paint(r){
 root.classList.toggle('wpBusy',r.Running)
 $('wpRun').disabled=r.Running||r.Paused
 $('wpTime').textContent=(r.Paused?'Проверки на паузе':r.Running?'Проверяю расширения…':r.At?'Проверено в '+new Date(r.At*1000).toLocaleTimeString('ru-RU'):'Ожидание проверки')+' · Профилей с расширениями: '+r.Profiles
 for(const [id,n] of Object.entries({wpN:r.Checked,wpH:r.High,wpR:r.Review,wpS:r.Skipped+r.StatusGaps})){
 const el=$(id);el.textContent=r.At?n:'—';el.className=n&&r.At?(id==='wpH'?'wpHot':id==='wpN'?'wpCool':'wpWarn'):''
 }
 $('wpRecheck').disabled=r.Running||r.Paused
 $('wpRepair').disabled=r.Running||r.Paused
 const browsers=$('wpBrowser')
 if(!browsers.options.length&&r.Browsers?.length){
 for(const name of r.Browsers)browsers.add(new Option(name,name))
 browsers.add(new Option('Другой',''))
 browsers.hidden=false
 }
 $('wpCount').textContent=r.Domains.toLocaleString('ru-RU')+' доменов и их поддомены · база MetaMask от 22.12.2026.'
 $('wpRules').textContent='Каждые 5 минут проверяются манифесты в стандартных профилях Chromium и Firefox. В базе Socket '+r.IDs+' ID и '+r.Hashes+' хешей XPI, включая связанные расширения. Отдельно проверяются Trust Wallet 2.68, подозрительные названия и сочетания разрешений.'
 $('wpTip').hidden=!r.High
 if(last!==r.Revision||lastPaused!==r.Paused){
 lastPaused=r.Paused
 solutions(r)
 if(r.High&&!root.querySelector('[aria-expanded=true]'))select('report')
 last=r.Revision
 }
 clearTimeout(scanTimer)
 scanTimer=setTimeout(()=>{if(!root.hidden&&!document.hidden)refresh()},r.Running?950:20000)
 }
 async function refresh(scan=false){
 const n=++sequence
 const action=scan===true?'scan':scan
 try{
 const r=await api('shield',action?{Action:action}:undefined)
 if(n!==sequence)return
 paint(r);$('wpProblem').textContent=''
 return r
 }catch(e){
 if(n!==sequence)return
 $('wpRun').disabled=false
 $('wpProblem').textContent=action==='repair'?e.message:'Проверка расширений недоступна. Повтори попытку.'
 if(action==='repair')$('wpFeedback').hidden=true
 }
 }
 async function check(){
 const out=$('wpURLResult')
 const raw=$('wpURL').value.trim()
 out.className='wpWarn'
 try{
 const u=new URL(/^https?:\/\//i.test(raw)?raw:'https://'+raw)
 if(!/^https?:$/.test(u.protocol)||!u.hostname.includes('.')||/^[a-z]+:\/\//i.test(raw)&&!/^https?:/i.test(raw))throw Error()
 const host=u.hostname.toLowerCase().replace(/\.$/,'')
 const d=await api('shield',{Action:'domain',Host:host})
 if(raw!==$('wpURL').value.trim())return
 if(d.Matched){out.className='wpHot';out.textContent='Закрой страницу и не подписывай запросы. Домен в списке фишинга · '+d.Matched+'. Если уже выдал разрешения, проверь их в кошельке с доверенного устройства.';return}
 const issues=[]
 if(u.username||u.password)issues.push('скрытый адрес после @')
 if(host.includes('xn--'))issues.push('международное имя, проверь похожие символы')
 if(u.protocol==='http:')issues.push('соединение без HTTPS')
 const brands={metamask:'metamask.io',phantom:'phantom.com',rabby:'rabby.io',trustwallet:'trustwallet.com',trezor:'trezor.io',ledger:'ledger.com'}
 for(const [name,site] of Object.entries(brands)){
 if(host.replaceAll('-','').includes(name)&&host!==site&&!host.endsWith('.'+site))issues.push('похож на '+site+', но домен другой')
 }
 if(!issues.length)out.className=''
 out.textContent=host+' · '+(issues.length?issues.join(' · '):'совпадений в снимке нет. Это не гарантия безопасности.')
 }catch{out.textContent='Нужна корректная ссылка HTTP или HTTPS либо доменное имя.'}
 }
 function show(visible){
 root.hidden=!visible
 if(!visible)clearReview()
 if(visible){enter(root);refresh('sync')}else clearTimeout(scanTimer)
 }
 function motion(still){document.documentElement.classList.toggle('pgStill',still)}
 function start(request,windows){
 api=request;win=windows
 const sky=document.createElement('div')
 sky.innerHTML=[1,2].map(n=>`<svg viewBox="0 0 1600 260" preserveAspectRatio="none"><defs>
 <linearGradient id="tide${n}"><stop stop-color="#6574fa" stop-opacity="0"/><stop offset=".27" stop-color="#b35cff"/><stop offset=".5" stop-color="#648dff"/><stop offset=".7" stop-color="#49ffeb"/><stop offset="1" stop-color="#408fff" stop-opacity="0"/></linearGradient>
 <path id="line${n}" d="M0 140 C340 330 430 -94 780 106 S1220 -36 1600 132"/></defs>
 <g fill="none" stroke="url(#tide${n})"><use href="#line${n}" stroke-width="45" opacity=".045"/><use href="#line${n}" stroke-width="18" opacity=".08"/><use href="#line${n}" stroke-width="6" opacity=".22"/><use href="#line${n}" stroke-width="1.8"/><use href="#line${n}" y="14" opacity=".36"/></g></svg>`).join('')
 sky.id='pgSky';sky.setAttribute('aria-hidden','true');document.body.prepend(sky)
 root=document.createElement('section')
 root.id='webPulse';root.innerHTML=panel
 if(win)$('body').before(root)
 else $('guard').prepend(root)
 $('wpOS').textContent=win?'Windows · контроль смены владельца буфера без чтения текста, сверка кода кошельков, AMSI и интеграция с Defender. Состояние и пропуски показаны ниже.':'macOS и Linux · контроль изменений кода Chromium. Проверки ClamAV требуют установленного движка и баз. Наличие датчика простоя зависит от системы.'
 for(const b of root.querySelectorAll('[data-w]'))b.onclick=()=>select(b.getAttribute('aria-expanded')==='true'?'':b.dataset.w)
 solutions=window.PulseBrowserPanel($,refresh)
 $('wpRun').onclick=()=>{$('wpRun').disabled=true;refresh(true)}
 $('wpTest').onclick=check
 $('wpTx').oninput=()=>{$('wpRisk').hidden=true}
 $('wpReset').onclick=clearReview
 $('wpReview').onclick=()=>{
 const r=pulseReview($('wpTx').value)
 clearReview()
 const out=$('wpRisk')
 out.className=r.level===2?'wpHot':'wpWarn'
 out.textContent=[r.title,...r.lines,'При сомнении отклони запрос. Если уже подписал, проверь выданные права и отзови ненужные с доверенного устройства.'].join('\n')
 out.hidden=false;enter(out)
 }
 $('wpURL').onkeydown=e=>{if(e.key==='Enter'){e.preventDefault();check()}}
 $('wpURL').oninput=()=>{$('wpURLResult').textContent=''}
 $('wpURL').addEventListener('paste',()=>{setTimeout(()=>{if($('wpURL').value.trim())check()},0)})
 $('wpBrowser').onchange=()=>{if(!$('wp-block').hidden)select('')}
 $('wpExport').onclick=async()=>{
 if(!$('wp-block').hidden){select('');return}
 const b=$('wpExport'),result=$('wpConnectStatus')
 b.disabled=true;$('wpBrowser').disabled=true
 result.textContent='Готовлю и проверяю файлы…'
 $('wpPath').textContent='';$('wpCopy').hidden=true
 select('block')
 try{
 const data=await api('shield',{Action:'connect',Browser:$('wpBrowser').value})
 $('wpPath').textContent=data.Path
 $('wpCopy').textContent='Скопировать путь'
 $('wpCopy').hidden=false
 result.textContent=data.Guided?'Файлы проверены. Следуй инструкции в браузере или шагам ниже.':data.Opened?'Папка открыта. Выбери её в браузере.':'Файлы проверены. Скопируй путь для установки.'
 }catch(e){result.textContent=e.message}
 finally{b.disabled=false;$('wpBrowser').disabled=false}
 }
 $('wpCopy').onclick=async()=>{
 try{await navigator.clipboard.writeText($('wpPath').textContent);$('wpCopy').textContent='Путь скопирован'}catch{$('wpCopy').textContent='Выдели путь ниже'}
 }
 const awake=()=>{
 document.documentElement.classList.toggle('pgPause',document.hidden)

 }

 let settled
 const sync=()=>{
 clearTimeout(settled)
 if(document.hidden||root.hidden)return
 refresh('sync')
 // Chromium can save the new extension state after focus has returned.
 settled=setTimeout(()=>{if(!document.hidden&&!root.hidden)refresh('sync')},5500)
 }
 window.addEventListener('focus',sync)
 document.addEventListener('visibilitychange',()=>{awake();sync()})
 awake();show(!win)
 }
 function resolve(){
 select('report')
 root.scrollIntoView({block:'start'})
 $('wpSolutions').focus({preventScroll:true})
 refresh('sync')
 }
 return {start,show,motion,enter,resolve}
})()
