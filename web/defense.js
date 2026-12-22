'use strict'
let guardData=null,guardRequest=0
async function loadDefense(){
 const n=++guardRequest
 const [report]=await Promise.all([api('defense'),loadCoverage()])
 if(n===guardRequest)guardData=report
}
function guardBanner(d){
 const b=$('#guardBanner')
 b.hidden=page==='defense'||!d||!(d.Unread||d.Issue||d.ScanIssue)
 if(!b.hidden)b.textContent='Pulse Guard   ·   '+(d.Issue||d.ScanIssue||('Новых предупреждений — '+d.Unread))+'   →'
}
async function defenseAck(v){
 const n=++guardRequest
 const report=await api('defense/read',{Through:Number(v)})
 if(n===guardRequest)guardData=report
 if(L)L.Defense=report
 guardBanner(report)
 render()
 toast('Просмотренные события остались в истории')
}
function defenseHelp(){
 modal('Как работает Pulse Guard',`
 <p>Guard работает в трее вместе с Pulse. Состояние автозапуска показано на панели. Закрытие окна не останавливает наблюдение.</p>
 <h3>Во время простоя</h3><p>После пяти минут без ввода Guard сравнивает активность с недавней работой за ПК. Снимки процессов и CPU идут раз в 3 секунды. Внешние TCP-соединения и загрузка движков GPU проверяются раз в 12 секунд. После возврата Guard ещё 30 секунд следит за резким падением нагрузки и завершением процессов. При сне и выключенном компьютере замеров нет.</p>
 <h3>Защита браузера</h3><p>Панель в начале раздела проверяет идентификаторы и запрошенные права расширений Chromium и Firefox, а также хеши XPI. Для блокировки известных фишинговых доменов подключи фильтр в браузере. В разделе «Что защищено» указаны возможности и ограничения.</p>
 <h3>Кошельки и расширения</h3><p>Проверяются файлы расширений Chrome, Edge, Яндекс Браузера, Brave и Vivaldi. Guard отслеживает манифесты и изменения кода расширений кошельков. Используются известные идентификаторы, локальный список и подсказки в названии. Совпадение имени не подтверждает подлинность. Первая сверка создаёт локальный образец для каждой версии. Полное хеширование идёт при старте и раз в 12 часов. Между проверками Guard отслеживает размеры и время изменения файлов примерно раз в 5 минут.</p>
 <h3>Приватность и ограничения</h3><p>Guard не читает содержимое буфера. Он отслеживает быструю смену владельца текста другим процессом при активном исходном окне. Такое бывает и с менеджерами буфера. В окне доступно до 500 событий. Расширенный журнал находится в папке Guard внутри каталога из раздела «О мониторе». Файлы journal.jsonl и journal.jsonl.prev ограничены примерно 64 МиБ каждый. Срок хранения зависит от активности. Содержимое кошельков, команды и адреса назначения в журнал не записываются. Автозагрузка включает Run, RunOnce и папки Startup. Антивирус оценивается по данным Windows.</p>
 <p>События служат поводом для проверки. Короткие запуски между замерами, новые угрозы на сайтах, подмена транзакций и вредоносные разрешения смарт-контрактов могут остаться незамеченными. Сам Guard не удаляет файлы. Defender обрабатывает обнаружения согласно настройкам Windows.</p>`)
}
function defenseItem(id){
 const e=guardData?.Events?.find(e=>String(e.ID)===id)
 if(!e)return
 const advice=window.PulseAdvice(e.Kind,true)
 const browser=['extension','wallet','clip','browser'].includes(e.Kind)
 const av=['av','defender','restricted','content','script','browser','wallet','detection','signature'].includes(e.Kind)
 const steps=(browser?btn('resolveBrowser','Решения для браузера','defense'):'')+
  (av?btn('security','Открыть защиту Windows','defense'):'')+
  (e.Kind==='startup'?btn('openStartup','Открыть автозагрузку'):'')+
  (['return','launch','sustained','load','network','exit'].includes(e.Kind)?btn('resolveProcesses','Посмотреть процессы'):'')+
  (e.Kind==='redirect'?btn('covInfo','Проверить покрытие'):'')
 modal(e.Title,`<p>${esc(new Date(e.At*1000).toLocaleString('ru-RU'))} · ${e.Away?'Во время простоя':'Вне простоя'}</p>
 <p>${esc(e.Detail)}</p>${e.PID?`<h3>${esc(e.Name||'Процесс')} · PID ${e.PID}</h3><p>Родительский PID ${e.Parent||'неизвестен'}</p>${e.Path?pathBlock(e.Path):'<p>Путь недоступен</p>'}`:e.Path?pathBlock(e.Path):''}
 ${e.Level||steps||e.Kind==='gap'?`<h3>Что делать</h3><div class="guardAdvice">${esc(advice)}</div><div class="covActions">${steps}</div><p>Запись остаётся в истории. Отметка о прочтении не устраняет причину.</p>`:''}`)
}
function defenseView(){
 const d=guardData
 if(!d)return empty('Получаю журнал Guard…')
 const stale=Date.now()/1000-d.At>20
 const awake=d.Idle>=300
 const all=(d.Events||[]).slice().reverse()
 const events=all.filter(e=>find(e.Title,e.Detail,e.Name,e.Path,e.PID)&&
 (mode==='all'||mode==='warning'&&e.Level||mode==='idle'&&(e.Away||e.Kind==='return'||e.Kind==='away')||mode==='wallet'&&['wallet','extension','clip','browser'].includes(e.Kind)))
 const chips=[['Процессы',d.Processes],['Пик движка GPU',d.GPU?Math.round(d.GPUUse)+'%':'Нет данных'],['Внешние TCP',d.Network?d.TCP:'Нет данных'],['Версии под контролем',d.Wallets]]
 const notices=[d.Finding,d.Issue,d.ScanIssue,d.WatchIssue,d.Idle<0?'Не удалось определить время простоя':'',L.Monitoring?.StartError].filter(Boolean)
 const login=L.Monitoring?.StartPending?'Проверяю автозапуск':L.Monitoring?.StartOnLogin?'Запуск при входе включён':'Автозапуск не подтверждён'
 return `<div class="guardPage">
 <section class="panel guardPulse">
 <div class="guardTop"><div class="shield">${icon('defense')}</div><div><h2>${stale?'Нет свежих замеров':awake?'Наблюдение в простое':d.AwaySince?'Сравнение после возврата':'Фоновое наблюдение'}</h2>
 <small>Замер ${stamp(d.At)} · ${d.Idle<0?'Простой неизвестен':d.Idle<60?'Недавний ввод':'Без ввода '+Math.floor(d.Idle/60)+' мин'} · ${esc(login)}</small></div>
 <div class="guardCount ${d.Unread?'attention':''}"><b>${d.Unread}</b> новых предупреждений</div></div>
 <div class="guardChips">${chips.map(([title,value])=>`<div><small>${esc(title)}</small><b>${esc(value)}</b></div>`).join('')}</div>
 <div class="guardMeta"><span>Антивирус · ${esc(d.AV||'Проверка')}</span><span>Владельцы буфера · ${d.Clip?'Контроль включён':'Нет данных'}</span><span>Расширения · ${num(d.Extensions)}</span></div>
 <div class="guardMeta"><span>Журнал Defender · ${d.DefenderLog?'Подключён':'Нет данных'}</span><span>Профили под наблюдением · ${num(d.Watchers)}</span></div>
 <div class="guardMeta">${d.Progress?'Сверка файлов · '+esc(d.Progress):d.LastScan?'Файлы кошельков · '+num(d.Checked)+' · Проверка в '+stamp(d.LastScan):'Начинаю сверку файлов…'}</div>
 </section>
 ${coveragePanel()}
 ${notices.map(x=>`<div class="guardAdvice">${esc(x)}</div>`).join('')}
 <section class="panel"><div class="head"><h2>История наблюдения</h2>${d.Unread&&all.length?btn('defenseAck','Все прочитаны','',all[0].ID):'<span class="small">В окне до 500 событий</span>'}</div>
 <div class="guardFilter">${tabs('mode',{all:'Все',warning:'Предупреждения',idle:'Простой',wallet:'Кошельки и браузер'},mode,'pills')}</div>
 ${events.length?events.map(e=>`<button class="guardRow level${e.Level}" data-act="defenseItem" data-value="${e.ID}"><time>${stamp(e.At,true)}</time><span class="guardMarker"></span><span><b>${esc(e.Title)}${e.Level&&e.ID>d.Read?' · новое':''}${e.Level?' · Что делать':''}</b><small>${esc([e.Name,e.Detail].filter(Boolean).join(' · '))}</small></span>${icon('arrow')}</button>`).join(''):empty('Нет событий для этого фильтра')}
 </section></div>`
}
let cov=null,covSeq=0,covPrompt=false,covTable=null,covPageSeq=0
const covNames={denied:'Нет доступа',unknown:'Цель не подтверждена',direct:'Доступно напрямую',special:'Служебные и облачные',other:'Ошибки и ограничения',retry:'Повторно открыты',changes:'Изменения',content:'Ответы AMSI',failed:'Без результата AMSI'}
const covTime=t=>t?new Date(t*1000).toLocaleString('ru-RU',{day:'numeric',month:'short',hour:'2-digit',minute:'2-digit'}):'Нет данных'
async function loadCoverage(){
 const n=++covSeq,value=await api('coverage')
 if(n===covSeq)cov=value
}
function maybeGuardSetup(){
 if(!cov||covPrompt||cov.Prefs.Asked||cov.Busy||$('#modal').open||document.hidden)return
 covPrompt=true
 guardSetup(false)
}
function guardSetup(remove){
 const title=remove?'Отключить автопроверку Defender?':'Проверять компьютер в простое?'
 modal(title,`<div class="covSetup">
 <div class="guardTop"><div class="shield">${icon('defense')}</div><div><b>Pulse Guard</b><small>${remove?'Настройки компьютера':'Расширенная защита'}</small></div></div>
 ${remove?`<p>Guard перестанет запрашивать полные проверки. Windows попросит разрешение на удаление общего задания Pulse Guard для этого ПК. Это затронет другие профили на компьютере.</p><p>Запущенная проверка может продолжиться. Наблюдение за процессами и обычная защита Windows останутся включены.</p>`:`
 <p>Pulse уже наблюдает за процессами и дисками. После 5 минут без ввода он проверяет изменения небольшими порциями через антивирусный интерфейс Windows.</p>
 <h3>Полная проверка Defender</h3>
 <p>Guard запросит проверку через 30 минут простоя при низкой загрузке и питании от сети, если полной проверки не было 14 дней. Она может продолжаться после возвращения. Defender применяет системные правила, включая карантин.</p>
 <p>Для добавления задания Windows запросит права администратора для <b>Windows PowerShell</b>. Задание доступно пользователям этого ПК и запускает только Microsoft Defender. Сам Pulse продолжит работать с обычными правами.</p>`}
 <div class="covActions">${btn('covChoice',remove?'Отключить и удалить задание':'Включить через Windows','defense',remove?'disable':'enable','btn main')}${btn(remove?'close':'covChoice',remove?'Отмена':'Пока без задания','','decline')}</div></div>`)
}
async function covChoice(action){
 ++covSeq
 const value=await api('coverage',{Action:action})
 cov=value;covSeq++
 if($('#modal').open)$('#modal').close()
 if(['enable','disable'].includes(action))navigate('defense')
 if(action==='refresh')toast('Запросил состояние Defender')
 render()
}
function coveragePanel(){
 if(!cov)return ''
 const c=cov,s=c.AV
 const state=c.Checking?'Проверяю состояние':s.Running?'Идёт полная проверка':!s.Available?'Нет данных Defender':!s.Active?'Defender не активен':!s.Realtime?'Защита в реальном времени выключена':'Defender активен'
 const configured=s.Installed&&c.Prefs.Enabled
 const next=Math.max(!c.Prefs.NextIdle&&s.LastFull? s.LastFull+14*86400:0, Math.max(s.LastTask,c.Prefs.LastRequest)+86400)
 const plan=c.Paused?'На паузе':!s.StatusOK?'Планировщик недоступен':s.Conflict?'Проверьте задание Windows':!configured?'Автопроверка не включена':s.Running?'Проверка запущена':!s.Active?'Ожидаю Defender':next>Date.now()/1000?'Не раньше '+covTime(next):'Жду 30 минут простоя и питания от сети'
 const stats=[['В очереди',c.Queued],['Ответов AMSI',c.Analyzed],['Без результата',c.Failed],['Срабатываний',c.Detected]]
 return `<section class="panel covPanel"><div class="guardTop"><h2>Покрытие защиты</h2>${badge(c.Paused?'Пауза':c.Stage)}<button class="link" data-act="covInfo">Как считается</button></div>
 <div class="guardChips">${stats.map(([label,value])=>`<div><small>${label}</small><b>${num(value)}</b></div>`).join('')}</div>
 <div class="guardMeta">Изменения за сеанс · ${c.LastAt?'последняя попытка в '+stamp(c.LastAt):'ожидаю обработки файлов'}${c.LastFile?' · '+esc(c.LastFile):''}</div>
 ${c.Dropped?`<p class="guardAdvice">Пропущено при переполнении очереди · ${num(c.Dropped)}</p>`:''}
 <div class="covDisks">${(c.Disks||[]).map(d=>`<button data-act="covDisk" data-value="${attr(d.Path)}"><div><b>${esc(letter(d.Path))}</b><small>${d.At?num(d.Files)+' файлов учтено · '+covTime(d.At):'Идёт первичный учёт'}</small></div>
 <div><b>${d.At?num(d.Counts?.denied||0):'—'}</b><small>Нет доступа</small></div>
 <div><b>${d.At?num(d.Counts?.unknown||0):'—'}</b><small>Без подтверждения</small></div>
 <div><b>${d.At?num(d.Skipped):'—'}</b><small>Все пропуски</small></div>${icon('arrow')}
 ${d.At?`<small class="covWide">Цель доступна · ${num(d.Counts?.direct||0)} &nbsp; Служебных · ${num(d.Counts?.special||0)} &nbsp; Повторно открыто · ${num(d.Counts?.retry||0)} &nbsp; Изменений ссылок · ${num(d.Changes)} &nbsp; Вне очереди по лимиту · ${num(d.Deferred)}${d.Error?' · '+esc(d.Error):''}${d.Counts?.omitted?' · Не записано путей '+num(d.Counts.omitted):''}</small>`:''}</button>`).join('')||empty('Нет доступных локальных томов')}</div>
 <div class="guardMeta">Выбери диск, чтобы увидеть причины пропусков и недавние ответы AMSI. Число учтённых файлов показывает доступность для Pulse.</div>
 <div class="covAV"><div class="guardTop"><h2>${esc(state)}</h2>${btn('covChoice','Обновить','sync','refresh','link')}</div>
 <div class="guardMeta"><span>Полная · ${covTime(s.LastFull)}</span><span>Быстрая · ${covTime(s.LastQuick)}</span><span>Базы · ${covTime(s.Signature)}</span></div>
 <div class="guardMeta">Полная проверка в простое · ${esc(plan)}${s.LastTask?' · задание от '+covTime(s.LastTask)+(s.Running?'':' · код '+s.Result):''}</div>
 ${c.Message?`<div role="status" class="covMessage">${esc(c.Message)}</div>`:''}
 <div class="covActions">${!c.Busy?(configured?btn('covSetup','Отключить задание','','disable'):btn('covSetup','Включить автопроверку','defense','enable','btn main')):''}
 ${configured&&!s.Running?btn('covChoice',c.Prefs.NextIdle?'Отменить ближайшую':'При следующем простое','','next'):''}
 ${btn('covChoice',c.Paused?'Возобновить':'На паузу','',c.Paused?'resume':'pause')}
 ${btn('security','Безопасность Windows','defense')}${s.Installed&&!configured?btn('covSetup','Удалить задание','','disable'):''}</div></div></section>`
}

function covInfo(){
 modal('Как Guard проверяет файлы',`<p>Pulse последовательно обходит локальные фиксированные диски с буквами. Каждая строка в журнале описывает путь. Один отказ может скрывать целую папку. Ссылки не раскрываются, доступность цели проверяется отдельно на локальном диске. Открытие списка имён не означает проверку содержимого.</p>
 <h3>Изменения за сеанс</h3><p>В очередь попадают недавно изменённые программы, библиотеки, скрипты, ярлыки и документы с макросами. Первичный период — 48 часов. В приоритете скрытые файлы, загрузки, временные папки и автозагрузка. За один проход берётся до 32 768 файлов с диска, общая очередь до 65 536. В фильтрах диска доступны последние 2 048 попыток AMSI со всех дисков за сеанс.</p>
 <p>После 5 минут простоя при питании от сети и низкой нагрузке CPU (до 25 %) и GPU (до 45 %, если доступен замер) Guard передаёт до четырёх небольших файлов в секунду или по одному файлу размером до 4 МиБ в секунду, локальному провайдеру AMSI. Срабатывания входят в число ответов. Крупные, недоступные и изменившиеся при чтении файлы остаются без результата. Ответ провайдера не гарантирует безопасность.</p>
 <h3>Полная проверка</h3><p>При включённом задании Guard запрашивает Defender после 30 минут простоя, если последняя полная проверка была более 14 дней назад или её дата неизвестна. Действуют правила Windows, включая исключения, облачную защиту и карантин. Defender может продолжить работу после возвращения. Кнопка «При следующем простое» позволяет разово не ждать 14 дней. Между попытками проходит не менее суток. Точное покрытие отдельных файлов Windows не сообщает.</p><p>Пауза действует до возобновления или выхода из приложения. Она останавливает выдачу новых заданий AMSI и Defender. Учёт дисков и наблюдение продолжаются.</p>`)
}
async function covDisk(path){
 await loadCoverage()
 const d=cov.Disks?.find(v=>v.Path===path)
 if(!d)return
 if(!d.At){toast('Журнал появится после завершения обхода диска');return}
 covTable={Drive:path,Offset:0,Kind:'',Query:''}
 const opts=Object.entries(covNames).map(([v,n])=>`<option value="${v}">${n} ${['content','failed'].includes(v)?' · недавние':'· '+num((v==='changes'?d.Changes:d.Counts?.[v])||0)}</option>`).join('')
 modal('Покрытие · '+letter(path),`<p>Последний завершённый обход · ${covTime(d.At)}. В списке также показаны повторно открытые каталоги.</p>
 ${d.Counts?.omitted?`<p>За пределами журнала · ${num(d.Counts.omitted)}</p>`:''}
 <div class="covFilters"><select id="covKind" aria-label="Причина"><option value="">Все причины</option>${opts}</select><input id="covQuery" maxlength="240" placeholder="Поиск по пути или цели" aria-label="Путь или цель"></div>
 <div id="covResults" aria-live="polite"></div><div class="covActions">${btn('covRescan','Повторить обход','sync',path)}</div>`)
 let timer
 const update=()=>{covTable.Offset=0;covTable.Query=$('#covQuery').value;covTable.Kind=$('#covKind').value;showCovPage(0)}
 $('#covKind').onchange=update
 $('#covQuery').oninput=()=>{clearTimeout(timer);const input=$('#covQuery');timer=setTimeout(()=>{if(input===$('#covQuery'))update()},200)}
 await showCovPage(0)
}
async function showCovPage(delta){
 const el=$('#covResults'),n=++covPageSeq
 if(!el)return
 covTable.Offset=Math.max(0,covTable.Offset+delta)
 let p
 try{p=await api('coverage/details',covTable)}catch(e){if(n===covPageSeq)toast(e.message);return}
 if(n!==covPageSeq||el!==$('#covResults'))return
 const pager=`<div class="covActions">${covTable.Offset?btn('covPage','Назад','','-40'):''}<small>${p.Total?(covTable.Offset+1)+'–'+Math.min(p.Total,covTable.Offset+40)+' из '+num(p.Total):'Нет записей'}</small>${covTable.Offset+40<p.Total?btn('covPage','Дальше','','40'):''}</div>`
 el.innerHTML=pager+`<div class="covRows">${(p.Rows||[]).map(r=>`<article><b>${esc(r.Change||covNames[r.Kind])}</b><small>${esc(r.Detail)}</small>${pathBlock(r.Path)}${r.Target?`<small>Цель</small>${pathBlock(r.Target)}`:''}</article>`).join('')}</div>`
}
