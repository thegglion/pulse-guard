'use strict'
const $=s=>document.querySelector(s)
const escapeMap={'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}
const esc=v=>String(v??'').replace(/[&<>"']/g,c=>escapeMap[c])
const attr=esc
const glyphs={
 defense:'M12 2 3 6v5c0 5 4 9 9 11 5-2 9-6 9-11V6Z M7 12h3l2-4 2 7 1-3h2',
 clean:'M14 4l6 6-9 10H4l-2-2z M9 9l6 6 M16 20h6',
 spark:'M10 3c0 6 3 9 8 9-5 0-8 3-8 9 0-6-3-9-8-9 5 0 8-3 8-9z M19 2v6 M16 5h6',
 archive:'M3 4h18v5H3z M5 9v11h14V9 M10 13h4',
 drive:'M4 3h16v18H4z M15 10a3 3 0 11-6 0 3 3 0 016 0 M7 17h4 M16 17h1',
 database:'M20 6c0 4-16 4-16 0s16-4 16 0v12c0 4-16 4-16 0V6 M4 12c0 4 16 4 16 0',
 disc:'M22 12a10 10 0 11-20 0 10 10 0 0120 0 M15 12a3 3 0 11-6 0 3 3 0 016 0 M6 11l1-2 2-2',
 lock:'M5 10h14v11H5z M8 10V7a4 4 0 018 0v3 M12 14v3',
 media:'M3 4h18v16H3z M3 17l5-5 5 5 3-3 5 4 M14 9h1',
 trash:'M3 6h18 M9 6V3h6v3 M5 6l1 15h12l1-15 M10 10v7 M14 10v7',
 home:'M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z',
 folder:'M3 6a2 2 0 012-2h5l2 3h7a2 2 0 012 2v9a2 2 0 01-2 2H5a2 2 0 01-2-2z M3 10h18',
 proc:'M2 12h5l3-9 4 18 3-9h5',chat:'M20 14a4 4 0 01-4 4H9l-6 3V7a4 4 0 014-4h9a4 4 0 014 4z M8 8h7 M8 12h4',
 disk:'M3 13l3-9h12l3 9v5a2 2 0 01-2 2H5a2 2 0 01-2-2z M3 13h18 M16 16.5h1.7 M7 16.5h.2',
 plug:'M9 2v5 M15 2v5 M5 7h14 M7 7v5a5 5 0 0010 0V7 M12 17v5',
 log:'M3 11a9 9 0 119 10 9 9 0 01-7-3 M3 4v7h6 M12 7v5l3 2',
 sync:'M3 10a9 9 0 0116-4l2 3 M21 4v5h-5 M21 14a9 9 0 01-16 4l-2-3 M3 20v-5h5',
 search:'M18 10a7.5 7.5 0 11-15 0 7.5 7.5 0 0115 0z M16 16l5 5',
 plus:'M12 5v14 M5 12h14',arrow:'M4 12h16 M14 6l6 6-6 6',right:'M9 5l7 7-7 7',
 info:'M21 12a9 9 0 11-18 0 9 9 0 0118 0z M12 11v5 M12 7.5v.1',
 cpu:'M5 5h14v14H5z M9 9h6v6H9z M9 2v3 M15 2v3 M9 19v3 M15 19v3 M2 9h3 M2 15h3 M19 9h3 M19 15h3',
 code:'M7 6l-5 6 5 6 M17 6l5 6-5 6 M14 3l-4 18',box:'M12 2l9 5v10l-9 5-9-5V7z M3 7l9 5 9-5 M12 12v10',
 file:'M6 3h8l5 5v13H5V3z M13 3v6h6 M9 13h6 M9 17h4',close:'M5 5l14 14 M19 5L5 19',
 stop:'M5 5h14v14H5z',start:'M6 4l14 8-14 8z',growth:'M2 18l7-7 4 4 8-10 M14 5h7v7',
 save:'M12 3v12 M6 9l6 6 6-6 M4 17v4h16v-4',copy:'M9 8h11v13H9z M5 16H3V3h11v2'
}
glyphs.settings='M3 6h6m4 0h8M3 12h12m4 0h2M3 18h3m4 0h11 M13 6a2 2 0 1 1-4 0 2 2 0 1 1 4 0M19 12a2 2 0 1 1-4 0 2 2 0 1 1 4 0M10 18a2 2 0 1 1-4 0 2 2 0 1 1 4 0'
glyphs.review=glyphs.spark
glyphs.widget='M3 4h18v13H3z M9 21h6 M12 17v4 M6 11h2l2-4 3 7 2-4h3'
glyphs.tag='M3 3h9l9 9-9 9-9-9z M8 8h.1'
const icon=n=>`<svg class="ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${glyphs[n]||glyphs.box}"/></svg>`
const colors={codex:'#386cd9',mcp:'#8062cc',project:'#008976',self:'#187e94',other:'#677e98',cache:'#e8a343',data:'#3e74df',logs:'#16a695',deps:'#8a70d6',file:'#346cd5',start:'#078772',exit:'#a16b37',ram:'#c37c20',tag:'#7c5aca'}
const kindNames={external:'Внешние данные',codex:'Codex',mcp:'MCP',project:'Проект',other:'Windows',self:'Монитор',desktop:'Данные приложений',data:'Данные',logs:'Журналы',deps:'Зависимости',cache:'Кэш'}
const kindIcons={codex:'code',mcp:'plug',project:'folder',self:'proc',other:'box',desktop:'disk',system:'proc',link:'folder',tag:'folder',exit:'stop'}
const pages={home:'Обзор',defense:'Pulse Guard',disk:'На диске',review:'Разбор данных',clean:'Очистка',proc:'Процессы',folder:'Проекты',chat:'Чаты',plug:'MCP и навыки',log:'Журнал',settings:'Настройки'}
const statusNames={guard:'Автоочистка MCP',recycle:'Корзина',start:'Запуск',exit:'Завершение',link:'Привязка',growth:'Рост на диске',ram:'Рост RAM',tag:'Метка',system:'Монитор',file:'Файл'}
const units=['Б','КиБ','МиБ','ГиБ','ТиБ']
const formats=[0,1,2].map(n=>new Intl.NumberFormat('ru-RU',{maximumFractionDigits:n}))
const clocks=[new Intl.DateTimeFormat('ru-RU',{hour:'2-digit',minute:'2-digit',second:'2-digit'}),new Intl.DateTimeFormat('ru-RU',{day:'2-digit',month:'short',hour:'2-digit',minute:'2-digit'})]
function size(bytes,precision=1){
 const n=Math.max(0,bytes||0)
 const u=Math.min(4,Math.max(0,Math.floor(Math.log2(n||1)/10)))
 return formats[u?precision:0].format(n/1024**u)+' '+units[u]
}
const num=n=>(n||0).toLocaleString('ru-RU')
const stamp=(at,full=false)=>at?clocks[+full].format(at*1000):'—'
const sum=(list,field='Bytes')=>list.reduce((v,s)=>v+(s[field]||0),0)
const short=s=>s?.split('\\').pop()||'—'
const tile=(kind,glyph)=>`<span class="tile" style="--c:${colors[kind]||colors.other}">${icon(glyph||kindIcons[kind]||kind)}</span>`
const badge=(s,c='')=>`<span class="badge ${c}">${esc(s)}</span>`
const empty=t=>`<div class="blank">${esc(t)}</div>`
const btn=(action,text,glyph='',value='',cls='btn')=>`<button class="${cls}" data-act="${action}" data-value="${attr(value)}">${glyph?icon(glyph):''}${esc(text)}</button>`
const go=(text,page)=>`<button class="link" data-act="page" data-value="${page}">${text}${icon('arrow')}</button>`
const tileCell=(kind,title,sub,glyph)=>`<div class="cell">${tile(kind,glyph)}<div><b class="ellipsis" title="${attr(title)}">${esc(title)}</b>${sub?`<small class="ellipsis" title="${attr(sub)}">${esc(sub)}</small>`:''}</div></div>`
const table=(cols,rows,emptyText='По вашему запросу ничего не найдено')=>rows.length?`<div class="list"><table><thead><tr>${cols.map(h=>`<th class="${h[1]||''}">${h[0]}</th>`).join('')}</tr></thead><tbody>${rows.join('')}</tbody></table></div>`:empty(emptyText)
const tr=(a,v)=>`<tr tabindex="0" data-act="${a}" data-value="${attr(v)}">`
const ram=(n,cap,k)=>`<td class="ram">${size(n)}<div class="track"><i style="--w:${Math.min(100,n*100/(cap||1))}%;--c:${colors[k]||colors.codex}"></i></div></td>`
const stats=items=>`<div class="stats">${items.map(([t,v])=>`<div class="panel stat"><small>${esc(t)}</small><b>${esc(v)}</b></div>`).join('')}</div>`
const tabs=(action,items,current,cls='tabline')=>`<div class="${cls}">${Object.entries(items).map(([v,n])=>btn(action,n,'',v,v===current?'on':'')).join('')}</div>`
let page='home',mode='',filter='',period='15m',category='focus',revision=-1,L=null,C={Spaces:[],Chats:[],Servers:[],Skills:[],Roots:[],Custom:[],Issues:[]},events=[],plotData=[],busy=false
const find=(...v)=>!filter||v.join(' ').toLowerCase().includes(filter)
const key=location.hash.slice(1)||sessionStorage.getItem('pulse')
if(key){sessionStorage.setItem('pulse',key);history.replaceState(null,'','/')}
async function api(path,data){
 const options={headers:{'X-Pulse':key||''},signal:AbortSignal.timeout(path==='control'?55000:['preview','recycle','browse','compare'].includes(path)?185000:10000)}
 if(data){options.method='POST';options.body=JSON.stringify(data)}
 const r=await fetch('/api/'+path,options)
 if(!r.ok)throw Error(r.status===401?'Снова откройте Pulse через значок в трее.':(await r.text()).slice(0,140))
 return r.json()
}
let toastTimer
function toast(s){const t=$('#toast');t.hidden=false;t.textContent=s;clearTimeout(toastTimer);toastTimer=setTimeout(()=>t.hidden=true,3200)}
function renderNav(){
 $('#nav').innerHTML=Object.entries(pages).map(([k,n])=>`<button title="${n}" aria-label="${n}" data-act="page" data-value="${k}" class="${page===k?'on':''}">${icon(k)}<span>${n}</span></button>`).join('')
 $('#info').innerHTML=icon('info')+'<span>О мониторе</span>';$('#info').title='О мониторе'
 $('#title').textContent=page==='home'?'Центр управления':pages[page]
 $('#widget').innerHTML=icon('widget')+'<span>Виджет</span>'
 $('#refresh').innerHTML=icon('sync')+'Обновить учёт'
 $('#refresh').setAttribute('aria-label','Обновить учёт')
}
function navigate(next){
 selection.clear();chosen.clear();shownItems=[];currentItems=[]
 if(next==='review'){auditPage='safe';reviewScope='all';resetMarkFilters()}
 page=next;filter='';threshold=0;mode=({clean:'large',folder:'all',proc:'all',chat:'large',disk:'all',plug:'servers',log:'all'})[page]||''
 $('#modal').close();window.scrollTo(0,0);renderNav()
 PulseShield.show(page==='defense');PulseShield.enter($('#body'))
 let controls=''
 if(page==='plug')controls=btn('page','Настроить Codex','settings','settings')
 if(page==='proc')controls=tabs('sort',{RAM:'RAM',CPU:'CPU',ReadRate:'Чтение',WriteRate:'Запись'},ordering,'tog')
 if(page==='review')controls=btn('importance','Добавить метку','plus')
 if(page==='clean')controls=btn('bin','Корзина Windows','trash')
 if(page==='disk')controls=btn('page','Перейти к очистке','clean','clean','btn main')
 if(page==='folder')controls=btn('add','Добавить папку','plus','','btn main')
 if(page==='log')controls=btn('export','Сохранить JSON','save')
 if(page==='defense'){mode='all';controls=btn('defenseHelp','Что проверяется','info')}
 guardBanner(L?.Defense)
 $('#bar').innerHTML=['home','settings'].includes(page)?'':`<div class="toolbar"><label class="search">${icon('search')}<input type="search" id="query" autocomplete="off" placeholder="Поиск по разделу" aria-label="Поиск по разделу"></label>${controls}</div>`
 if($('#query'))$('#query').oninput=e=>{selection.clear();chosen.clear();markLimit=100;filter=e.target.value.toLowerCase().trim();render()}
 render()
 if(page==='log'||page==='defense')poll()
}
let metric='Used',chartFrom=0,chartSpan=0
const metricNames={Used:'Windows',Codex:'Codex',MCP:'MCP',Projects:'Проекты'}
function memoryChart(){
 const duration={'15m':900,'1h':3600,'24h':86400}[period],end=L.At
 let points=L.History.filter(p=>p.At>=end-duration)
 if(!points.length)points=[L]
 const start=Math.min(end-15,points[0].At),span=end-start
 const tick=Math.max(1,Math.floor(points.length/360))
 plotData=points.filter((p,i)=>i%tick===0||i===points.length-1)
 chartFrom=start;chartSpan=span
 const amounts=plotData.map(p=>p[metric])
 const margin=Math.max((metric==="Used"?100:10)*1024**2,(Math.max(...amounts)-Math.min(...amounts))*.25)
 const lo=Math.max(0,Math.min(...amounts)-margin),hi=Math.max(...amounts)+margin
 const coords=plotData.map(p=>[1000*(p.At-start)/span,117-102*(p[metric]-lo)/(hi-lo)])
 let groups=[[]]
 coords.forEach((v,i)=>{if(i&&plotData[i].At-plotData[i-1].At>Math.max(125,tick*100))groups.push([]);groups.at(-1).push(v)})
 const paths=groups.map(g=>`<path d="M${g.join(' L')} L${g.at(-1)[0]} 128 L${g[0][0]} 128 Z" fill="url(#ink)"/><path d="M${g.join(' L')}" stroke="#6affde" fill="none" stroke-width="2.4" vector-effect="non-scaling-stroke"/>`).join('')
 const pct=Math.round(100*L[metric]/(L.Total||1))
 return `<section class="panel livechart glass"><div class="head"><div class="row">${icon('cpu')}<h2>Оперативная память</h2></div>${tabs('period',{'15m':'15 мин','1h':'1 ч','24h':'24 ч'},period,'tog')}</div>
 <div class="figure"><div class="big">${size(L[metric])} <span>из ${size(L.Total)}</span></div>${badge(pct+' %',pct>85?'warn':'good')}</div>
 <div class="plot" aria-label="${metricNames[metric]} · RAM от ${size(Math.min(...amounts))} до ${size(Math.max(...amounts))}">
 <svg viewBox="0 0 1000 130" preserveAspectRatio="none"><defs><linearGradient id="ink" x1="0" x2="0" y1="0" y2="1"><stop stop-color="#56f4da" stop-opacity=".24"/><stop offset="1" stop-color="#56f4da" stop-opacity=".01"/></linearGradient></defs>
 ${[14,51,88,125].map(y=>`<path d="M0 ${y} H1000" stroke="#ffffff28" stroke-dasharray="4 5"/>`).join('')}${paths}
 <circle cx="996" cy="${coords.at(-1)[1]}" r="5" fill="#6affde"/></svg></div>
 <div class="xaxis">${[0,.25,.5,.75,1].map(t=>`<span>${t===1?'Сейчас':stamp(start+t*span).slice(0,span>360?5:8)}</span>`).join('')}</div>
 <div class="legend">${Object.entries(metricNames).map(([v,n])=>btn('metric',n+' '+size(L[v]),'',v,metric===v?'on':'')).join('')}</div></section>`
}
function eventList(items,full=false){
 if(!items.length)return empty('Пока нет событий по этому фильтру')
 return items.map(e=>`<div class="ev">${tile(e.Kind)}<div class="evmain"><b class="ellipsis" title="${attr(e.Name)}">${esc(e.Name)}</b><small>${esc([statusNames[e.Kind],e.Group,e.PID?'PID '+e.PID:'',e.Bytes?size(e.Bytes):'',(full||e.Kind==='file')?e.Detail:''].filter(Boolean).join(' · '))}</small></div><time>${stamp(e.At,full)}</time></div>`).join('')
}

let volumeTab='drive',threshold=0,selection=new Map(),moving=false,activeTicket=''
const types={
 drive:['Виртуальный диск','#b995ff','drive'],image:['Образ системы','#77aaff','disc'],
 database:['База данных','#4fe4d2','database'],backup:['Резервная копия','#ffb46f','archive'],
 dep:['Библиотеки','#ff9ad8','box'],logs:['Журнал','#71bdfb','log'],cache:['Кэш','#66eed8','spark'],
 chat:['История чатов','#85caff','chat'],folder:['Папка','#a5adff','folder'],data:['Данные','#62ded9','file'],
 media:['Медиа','#ff95ae','media'],zip:['Архив','#f9b56c','archive'],app:['Программа','#a39aff','box'],code:['Исходный код','#92b7ff','code'],other:['Файл','#94c4ee','file']
}
function decorate(k,title,sub){
 const [,color,glyph]=types[k]||types.other
 return `<div class="cell named"><span class="jewel" style="--shine:${color}">${icon(glyph)}</span><div><b title="${attr(title)}">${esc(title)}</b><small title="${attr(sub)}">${esc(sub)}</small></div></div>`
}
function describeFile(t){
 const p=t.Path.toLowerCase(),n=short(p),ext=n.split('.').at(-1)
 if(t.Dir)return ['folder','Папка проекта']
 if(n==='ext4.vhdx')return ['drive','Виртуальный диск Linux / WSL']
 if(['vhd','vhdx','vmdk','qcow2','vdi'].includes(ext))return ['drive','Диск виртуальной машины']
 if(n.startsWith('rollout-'))return ['chat','Локальная запись чата и действий Codex']
 if(n.startsWith('thread_history_'))return ['chat','Общая база истории Codex']
 if(n.startsWith('state_')&&n.includes('sqlite'))return ['database','Индекс проектов и чатов Codex']
 if(n.startsWith('logs_')&&n.includes('sqlite'))return ['logs','Служебные журналы Codex']
 if(/-wal$|-shm$|-journal$/.test(n))return ['database','Файл активной базы SQLite']
 if(n.endsWith('.bak')||p.includes('\\releases\\before-')||p.includes('\\backups\\'))return ['backup','Сохранённая копия для отката']
 if(t.Kind==='cache')return ['cache','Кэш приложения']
 if(['db','sqlite','sqlite3','db3','duckdb'].includes(ext))return ['database','Локальная база приложения']
 if(['iso','img','raw','squashfs','dmg','wim','esd'].includes(ext))return ['image',ext==='squashfs'?'Сжатая файловая система Linux':ext==='raw'?'Образ диска или загрузочного носителя':'Установочный образ системы']
 if(['zip','rar','7z','tar','xz','gz','zst'].includes(ext))return ['zip','Архив файлов']
 if(n.includes('.osm.'))return ['data','Данные карт OpenStreetMap']
 if(t.Kind==='deps'||p.includes('\\venv\\')||p.includes('\\node_modules\\'))return ['dep','Компонент среды разработки']
 if(['dll','exe','msi','sys'].includes(ext))return ['app','Программа или её компонент']
 if(['onnx','safetensors','gguf','ckpt'].includes(ext))return ['data','Веса модели машинного обучения']
 if(['mp4','mkv','mov','wav','webm','gif','png','jpg','jpeg','webp'].includes(ext))return ['media','Изображение, видео или звук']
 if(['npz','parquet','csv','npy','jsonl','ndjson','json'].includes(ext))return ['data','Набор данных']
 if(['log','etl'].includes(ext)||t.Kind==='logs')return ['logs','Журнал работы приложения']
 if(['js','ts','jsx','go','py','ps1','cs','cpp','html','css'].includes(ext))return ['code','Файл проекта']
 return ['other',ext&&ext!==n?'Файл '+ext.toUpperCase():'Файл без расширения']
}
function describeSpace(s){
 const p=s.Path.toLowerCase(),n=short(p),a=s.Top||[]
 const has=re=>a.some(f=>re.test(f.Path.toLowerCase()))
 if(has(/ext4\.vhdx$/))return ['drive','Виртуальный диск Linux','WSL и файлы окружения']
 if(has(/\.squashfs$|\.img$|\.iso$/))return ['image','Загрузочные образы','Установка ОС · '+s.Name]
 if(has(/comfyui/))return ['dep','ComfyUI · среда Python','Библиотеки обработки изображений и CUDA']
 if(s.Kind==='project'){
  const c=C.Chats.find(c=>samePath(c.Root,s.Path))
  const title=c&&/^new-chat/.test(n)&&c.Name?c.Name:s.Name
  const info=a.length?describeFile(a[0])[1]+' · '+short(a[0].Path):'Рабочая папка проекта'
  return ['folder',title,info]
 }
 if(s.Cache>0&&s.Bytes===s.Cache)return ['cache',s.Name,'Кэш приложения · данные могут появиться снова']
 const known={
  sessions:['chat','Чаты Codex','Записи диалогов и действий агентов'],
  archived_sessions:['chat','Архив чатов','Локальные записи архивных диалогов'],
  '.codex':['database','Общие базы Codex','Индекс, история и служебные данные'],
  'codex-runtimes':['dep','Среды выполнения Codex','Библиотеки и инструменты для задач'],
  plugins:['dep','Расширения Codex','Установленные плагины и версии навыков'],
  skills:['dep','Навыки Codex','Инструкции и файлы навыков'],
  attachments:['media','Вложения Codex','Файлы, добавленные в чаты'],
  generated_images:['media','Сгенерированные изображения','Локальная галерея Codex'],
  pulsecodex:['app','Pulse','Локальные журналы и данные окна'],
  partitions:['data','Профили браузера Codex','Сеансы, локальные данные и кэш сайтов'],
  'local storage':['data','Данные веб-приложений','Сохранённые настройки и состояние сайтов']
 }
 if(s.Kind==='external')return ['folder',s.Name,s.Owner?'Связано с '+short(s.Owner):'Внешняя папка · '+letter(s.Path)]
 if(Object.hasOwn(known,n))return known[n]
 return [s.Deps>s.Bytes*.55?'dep':'app',s.Name,a.length?describeFile(a[0])[1]+' · '+short(a[0].Path):'Данные приложения']
}
function diskRows(tab){
 if(tab==='folders')return C.Spaces.filter(s=>s.Bytes>0).map(s=>{
  const [type,title,sub]=describeSpace(s)
  return {...s,Dir:true,type,title,sub,owner:s.Name}
 })
 return C.Spaces.flatMap(s=>(tab==='cache'?s.Caches||[]:s.Top||[]).map(t=>{
  const [type,descr]=describeFile(t)
  const owner=describeSpace(s)[1],note=fileMark(t.Path)
  const detail=note?priorityMap[note.Level]+' · '+note.Reason:tab==='cache'?short(t.Path)+' · папка кэша':descr+' · '+owner
  return {...t,Dir:tab==='cache',type:tab==='cache'?'cache':type,title:tab==='cache'?owner:short(t.Path),sub:detail,owner}
 })).sort((a,b)=>b.Bytes-a.Bytes)
}
const taskNames={
 'vmmemwsl':'Виртуальная машина Linux · WSL',vmmem:'Память виртуальных машин',
 'memory compression':'Windows хранит часть памяти в сжатом виде',
 msmpeng:'Антивирус Microsoft Defender',svchost:'Системные службы Windows',
 dwm:'Отрисовка окон и рабочего стола',explorer:'Проводник и панель задач Windows',
 'secure system':'Изолированная область Windows',searchindexer:'Индекс поиска Windows',
 taskmgr:'Диспетчер задач Windows',chrome:'Google Chrome · вкладки и расширения',
 msedge:'Microsoft Edge · вкладки и расширения',msedgewebview2:'Встроенное веб-окно приложения',
 firefox:'Браузер Mozilla Firefox',discord:'Голосовые каналы и чаты Discord',
 telegram:'Приложение для обмена сообщениями',node:'Среда JavaScript · Node.js',python:'Интерпретатор Python',
 pythonw:'Фоновый процесс Python',cmd:'Командная строка Windows',conhost:'Служба консоли Windows',
 pwsh:'Консоль PowerShell',powershell:'Windows PowerShell',code:'Редактор Visual Studio Code'
}
const toolNames={github:'Работа с репозиториями GitHub',memory:'Граф памяти MCP',filesystem:'Доступ к локальным файлам',playwright:'Управление браузером','sequential-thinking':'Пошаговое рассуждение',pulse:'Запросы к монитору Pulse'}
function processCaption(p){
 const name=p.Name.toLowerCase().replace(/\.exe$/,'')
 if(p.Launcher)return 'Оболочка npx для запуска сервера'
 if(p.Kind==='mcp')return ['cmd','conhost'].includes(name)?taskNames[name]+' · MCP':toolNames[p.Group||p.Name]||'Локальный сервер MCP'
 if(p.Kind==='project')return p.Root?'Проект · '+short(p.Root):'Процессы проекта'
 if(p.Kind==='self')return name==='msedgewebview2'?'Окно Pulse · WebView2':'Монитор ресурсов Pulse'
 if(p.Kind==='codex')return 'Приложение Codex и его компоненты'
 return taskNames[name]||'Программа Windows · '+p.Name
}
function memoryRows(){
 return L.Groups.slice(0,7).map((g,i)=>({
  Path:i,Bytes:g.RAM,type:({mcp:'dep',project:'folder',codex:'code',self:'cache'})[g.Kind]||'app',
  title:g.Name,sub:processCaption(g)+' · '+g.Count+' '+plural(g.Count,'процесс','процесса','процессов')
 }))
}
function plural(n,one,few,many){return n%100>=11&&n%100<=14?many:n%10===1?one:n%10>=2&&n%10<=4?few:many}
function overview(){
 const d=device(),all=C.Spaces,total=d?d.Total:sum(all)
 const dev=sum(all.filter(s=>s.Kind==='project'||s.Owner&&s.Kind==='external'))
 const core=sum(all.filter(s=>s.Kind==='codex'||(s.Kind==='external'&&!s.Owner&&short(s.Path).toLowerCase()==='codex'))),apps=Math.max(0,total-core-dev)
 const s=L.Status,onDrive=d&&volumeTab==='drive'
 const data=d?[['Занято',d.Used,'#b3a5ff'],['Свободно',d.Free,'#5de7fe']]:[['Проекты',dev,'#b3a5ff'],['Приложения',apps,'#5de7fe'],['Codex',core,'#ff93cb']]
 let start=0
 const circle=data.map(([n,v,c])=>{
  const part=100*v/(total||1),offset=start
  start+=part
  return `<circle cx="71" cy="71" r="58" pathLength="100" stroke="${c}" stroke-dasharray="${Math.max(0,part-1.6)} 100" stroke-dashoffset="${-offset}"/>`
 }).join('')
 if(!d&&volumeTab==='drive')volumeTab='folders'
 const inMemory=volumeTab==='ram'
 const selected=onDrive?[]:inMemory?memoryRows():diskRows(volumeTab).slice(0,7)
 const active=L.Groups.filter(g=>g.Kind==='mcp')
 const launch=L.Procs.filter(p=>p.Kind==='mcp'&&p.Launcher)
 const count=active.reduce((a,g)=>a+family(g).chains,0)
 const front=d?d.Used:total
 const cards=`<section class="glass storageHero">
 <div class="between"><div class="heroLabel">${icon('disk')} ${d?driveLabel(d):'Папки Pulse'}</div>${scopeTabs(true)}</div>
 <div class="summaryBody">
 <div class="prism"><svg viewBox="0 0 142 142" stroke-width="16" fill="none"><circle cx="71" cy="71" r="58" stroke="#ffffff13"/>${circle}</svg><div><b>${total?size(front).split(' ')[0]:'…'}</b><span>${total?size(front).split(' ')[1]+(d?' занято':''):'Замер'}</span></div></div>
 <div class="breakdown">${data.map(([n,v,c])=>`<div><span><i style="--c:${c}" class="dot"></i>${n}</span><b>${total?size(v):'—'}</b></div>`).join('')}${d?`<div><span>Ёмкость</span><b>${d.Total?size(d.Total):'—'}</b></div>`:''}</div>
 </div>
 <div class="heroFoot between"><span>${d?esc(visibleStatus(d)):s.Scanning?`Сканирование · ${s.Done} / ${s.Total||'…'}`:`${num(sum(all,'Files'))} файлов · по папкам${sum(all,'Skipped')?' · есть пропуски':''}`}</span>${go('Подробнее','disk')}</div>
 </section>`
 const ramCard=memoryChart()
 return `<div class="summaries">${cards}${ramCard}</div>
 <div class="dashboard">
 <section class="glass giant">
 <div class="head"><h2>${inMemory?'Что занимает память':onDrive?(d.All?'Что занимает место':'Что занимает место на '+letter(d.Path)):'Учёт Pulse · все диски'}</h2>${inMemory?go('Все процессы','proc'):volumeTab==='cache'?btn('clearView','Все папки','arrow','','link'):volumeTab==='folders'?btn('trackedPage','Все папки','arrow','','link'):go('Все объекты',onDrive?'disk':'clean')}</div>
 ${tabs('volume',{...(d?{drive:d.All?'Все диски':'Весь '+letter(d.Path)}:{}),folders:'Папки Pulse',large:'Крупные файлы',cache:'Кэш',ram:'RAM'},volumeTab,'pills')}
 <div class="rank">${onDrive?(d.Items?.length?d.Items.slice(0,6).map(t=>volumeRank(t,d.Items[0].Bytes)).join(''):scanInfo(d)):selected.map(t=>`<button class="rankRow" data-act="${inMemory?'group':volumeTab==='folders'?'space':volumeTab==='cache'?'browse':'detail'}" data-value="${attr(t.Path)}">
 ${decorate(t.type,t.title,t.sub)}
 <span class="value">${size(t.Bytes)}<i class="line"><i style="--c:${types[t.type][1]};--w:${100*t.Bytes/(selected[0].Bytes||1)}%"></i></i></span>${icon('right')}</button>`).join('')||empty(s.Scanning?'Собираю размеры папок…':'По этому фильтру данных пока нет')}</div>
 </section>
 <div class="quick">
 <section class="glass cleanNow"><div class="heroLabel">${icon('spark')} Оценка очистки</div>
 <div class="cleanValue">${estimate(audit.Eligible)}</div><p>Все проекты · после очистки Корзины</p>
 ${btn('openAudit','Разобрать данные','arrow','all','actionGlow')}</section>
 <section class="glass mcpNow">
 <div class="head"><h2>Серверы MCP</h2>${btn('page','','arrow','plug','circleButton')}</div>
 <div class="mcpNumbers">${size(L.MCP)}</div>
 <div class="summaryHint">${count} ${plural(count,'запуск','запуска','запусков')} · ${sum(active,'Count')} ${plural(sum(active,'Count'),'процесс','процесса','процессов')}</div>
 <div class="mcpBars">${active.slice(0,4).map(g=>`<button data-act="group" data-value="${L.Groups.indexOf(g)}"><i></i><span>${esc(g.Name)}</span><b>${size(g.RAM,0)}</b></button>`).join('')}</div>
 <button data-act="page" data-value="plug" class="shellTip">${icon('info')}${launch.length?`Оболочки npx · ${size(sum(launch,'RAM'))}`:'Нет обнаруженных оболочек npx'}</button>
 </section>
 </div></div>`
}
function family(g){
 const list=L.Procs.filter(p=>p.Kind==='mcp'&&p.Group===g.Name)
 const ids=new Map(list.map(p=>[p.PID,p]))
 const chains=list.filter(p=>!ids.has(p.Parent)||ids.get(p.Parent).Started>p.Started).length
 const aux=list.filter(p=>p.Launcher||/^(cmd|conhost|npx|npm)\.exe$/i.test(p.Name))
 return {chains,aux,ram:sum(aux,'RAM'),list}
}
function explanation(g){
 if(g.Kind!=='mcp')return `<p>${esc(processCaption(g))}</p>`
 const f=family(g)
 return `<p>${esc(processCaption(g))} · активных запусков — ${f.chains}. Вспомогательные процессы занимают ${size(f.ram)}. У каждого сеанса могут быть собственные права, рабочая папка и состояние.</p>`
}
function fileProtect(t){
 if(protectedByMark(t.Path))return 'Защищено меткой «Хранить»'
 if(t.Blocked)return t.Blocked
 const p=t.Path.toLowerCase()
 if(t.type==='drive')return 'Виртуальный диск'
 if(/\\\.codex\\(sessions|archived_sessions)\\/.test(p))return 'История чатов'
 if(/\\\.codex\\/.test(p)&&!p.includes('\\.codex\\cache\\')&&!p.includes('\\.codex\\worktrees\\')&&!p.endsWith('\\.codex\\cache'))return 'Служебные файлы Codex'
 if(!p.includes('\\releases\\before-')&&!p.includes('\\backups\\')&&/\.(db|sqlite|sqlite3|db3|duckdb)(-wal|-shm|-journal)?$/.test(p))return 'Рабочая база'
 return ''
}
function selectBox(t){
 const block=fileProtect(t)
 return block?`<span class="guard" title="${attr(block)}" aria-label="${attr(block)}">${icon('lock')}</span>`:
 `<label class="choose"><input type="checkbox" data-pick="${attr(t.Path)}" aria-label="Выбрать ${attr(short(t.Path))}" ${selection.has(t.Path)?'checked':''}></label>`
}
function itemRow(t){
 const block=fileProtect(t)
 return `<div class="itemRow">${selectBox(t)}
 <button data-act="${t.Dir?'browse':'detail'}" data-value="${attr(t.Path)}">
 ${decorate(t.type,t.title,block?block+' · '+t.sub:t.sub)}
 <span class="value">${t.Bytes<0?'Открыть':size(t.Bytes)}${t.Links>1?`<small>${t.Links} ссылки</small>`:''}</span>${icon('right')}</button>
 <button class="reveal" title="Показать в Проводнике" data-act="reveal" data-value="${attr(t.Path)}">${icon('folder')}</button></div>`
}
function pickBar(){
 const a=[...selection.values()],extra=a.some(v=>v.Bytes<0)
 return `<div class="pickbar"><span>${a.length?'Выбрано '+a.length+(extra?'':' · '+size(sum(a))):'Отметьте файлы или папки'}</span>
 <div class="row">${a.length?btn('reset','Снять выбор')+btn('preview','Проверить и удалить','trash','','btn danger'):btn('bin','Корзина Windows','trash')}</div></div>`
}
let currentItems=[]
function cleanup(){
 const all=diskRows(mode)
 currentItems=all.filter(t=>t.Bytes>=threshold&&find(t.title,t.sub,t.owner,t.Path,t.type))
 const view=currentItems.slice(0,200)
 return `<div class="glass cleanTable">
 <div class="head wrap"><h2>Ручная очистка</h2>${btn('openAudit','Проверенные кандидаты · '+estimate(audit.Eligible),'spark','all')}</div>
 <div class="head"><h2>Выбор для очистки</h2><span class="muted">${view.length} из ${currentItems.length} · ${size(sum(currentItems))}</span></div>
 <div class="filters">${tabs('mode',{large:'Крупные файлы',cache:'Папки кэша'},mode,'pills')}
 ${tabs('limit',{'0':'Все','1':'от 1 ГиБ','5':'от 5 ГиБ','10':'от 10 ГиБ','30':'от 30 ГиБ'},String(threshold/1024**3),'pills')}</div>
 <p class="hint">${mode==='cache'?'Здесь показаны найденные папки кэша без защищённых каталогов. Закройте использующие их программы. Кэш может создаться заново.':'До 10 крупнейших файлов в каждой папке учёта. Нажмите на имя для разбора. Для просмотра остальных откройте нужную папку в разделе «На диске».'}</p>
 ${view.map(itemRow).join('')||empty('Нет совпадений. Измените фильтр или дождитесь подсчёта.')}
 ${pickBar()}</div>`
}


let shownItems=[],browseState=null
function describeEntry(t,owner=''){
 const [type,descr]=describeFile(t)
 const note=fileMark(t.Path)
 if(note)return {...t,type,title:short(t.Path),sub:priorityMap[note.Level]+' · '+note.Reason}
 return {...t,type:t.Kind==='cache'?'cache':type,title:short(t.Path),sub:t.Dir?(t.Kind==='cache'?'Кэш приложения':t.Kind==='deps'?'Среда и зависимости':'Открыть папку'):descr+(t.Links>1?' · несколько жёстких ссылок':'')+(owner?' · '+owner:'')}
}
function spaceBody(s){
 if(!s)return '<p>Объём папки ещё не определён.</p>'
 const [type,title,sub]=describeSpace(s)
 selection.clear();refreshPicks()
 const groups=(s.Folders||[]).slice(0,6)
 const list=(s.Top||[]).map(t=>describeEntry(t))
 shownItems=list;browseState=null
 return `<p>${esc(sub)}</p>${pathBlock(s.Path)}
 <div class="row wrap">${btn('browse','Все файлы','folder',s.Path,'btn main')}${guideButton(s.Path)}${btn('reveal','Показать в Проводнике','arrow',s.Path)}</div>`
 +stats([['На диске',spaceSize(s)],['Кэш',size(s.Cache)],['Файлы',num(s.Files)]])+
 (s.Skipped?`<p class="note">Частичный подсчёт. Пропущено объектов или веток — ${s.Skipped}.</p>`:'')+
 (groups.length?`<h3>Внутри папки</h3>${groups.map(d=>`<button class="selector" data-act="browse" data-value="${attr(d.Path)}"><span>${esc(short(d.Path))}<small>${esc(dirInfo(d))}</small></span><span>${size(d.Bytes)} ›</span></button>`).join('')}`:'')+
 `<h3>Крупнейшие файлы</h3>${list.map(itemRow).join('')||empty('Нет файлов')}${pickBar()}`
}
function dirInfo(d){
 const m=fileMark(d.Path)
 if(m)return priorityMap[m.Level]+' · '+m.Reason
 return ({data:'Данные приложения',releases:'Сохранённые версии и сборки',work:'Рабочие файлы чата',outputs:'Результаты работы','.build':'Материалы сборки',validation:'Проверка результатов',venv:'Окружение Python',node_modules:'Библиотеки Node.js',dist:'Собранное приложение',logs:'Журналы работы'})[short(d.Path).toLowerCase()]||kindNames[d.Kind]||'Вложенная папка'
}
function getItem(path){
 return ($('#modal').open&&shownItems.find(t=>t.Path===path))||currentItems.find(t=>t.Path===path)||diskRows('large').find(t=>t.Path===path)||diskRows('cache').find(t=>t.Path===path)
}
function details(path){
 const t=getItem(path)
 if(!t)return toast('Обновите список файлов')
 const block=fileProtect(t),what=describeFile(t)
 const more=t.Links>1?'У файла несколько жёстких ссылок. Удаление одной ссылки не освободит место, пока остаются другие.':
 ({drive:'Содержит целую файловую систему. Удаление приведёт к потере данных виртуальной машины.',image:'Может использоваться при установке или восстановлении системы. Убедитесь, что этот образ больше не нужен.',backup:'Нужен для восстановления прежней версии. Проверьте, остались ли другие резервные копии.',database:'Может содержать историю работы приложения и собранные данные.',dep:'После удаления библиотек проект может перестать запускаться.',cache:'Программе может понадобиться заново собрать или загрузить эти данные.',chat:'Эти записи использует Codex. Управляйте чатом в самом Codex.'})[what[0]]||'Проверьте назначение и путь. Назначение определено по имени и типу файла.'
 modal(short(t.Path),`<p>${esc(what[1])}</p>${pathBlock(t.Path)}
 ${stats([['Размер',size(t.Bytes,2)],['Обновление',stamp(t.Updated,true)],['Ссылок на файл',t.Links||'—']])}
 <p>${more}</p>${block?`<p class="note">Защищено · ${esc(block)}</p>`:''}
 <div class="row wrap">${guideButton(t.Path)}${btn('reveal','Показать в Проводнике','folder',t.Path)}${btn('browse','К папке','arrow',t.Path.slice(0,t.Path.lastIndexOf('\\')))}
 ${block?'':btn('single','В корзину','trash',t.Path,'btn danger')}</div>`)
}
async function browse(path,offset=0){
 const res=await api('browse',{Path:path,Offset:offset})
 selection.clear();refreshPicks()
 shownItems=(res.Rows||[]).map(t=>describeEntry(t))
 browseState=res
 const up=path.slice(0,path.lastIndexOf('\\'))
 modal(short(path),`${pathBlock(path)}<div class="between">
 <div class="row wrap">${guideButton(path)}${res.Root===path?btn('space','К сводке','folder',path):btn('browse','На уровень выше','folder',up)}
 ${btn('reveal','В Проводнике','arrow',path)}</div><span class="muted">Объектов · ${res.Total}</span></div>
 <div class="directory">${shownItems.map(itemRow).join('')||empty('Папка пуста')}</div>
 <div class="between">${offset>0?btn('more','Назад','',String(offset-100)):''}${offset+100<res.Total?btn('more','Ещё 100','arrow',String(offset+100)):''}</div>
 ${pickBar()}`)
}
async function preview(paths,reviewed=false){
 if(paths.length===0||paths.length>50)throw Error('Выберите от 1 до 50 объектов')
 const plan=await api('preview',{Paths:paths,Reviewed:reviewed})
 activeTicket=plan.Ticket
 const warnings=plan.Items.some(v=>v.Links>1)?' Есть жёсткие ссылки. Под теми же данными могут оставаться другие имена.':''
 modal('Перенести в корзину Windows?',`
 <p>Проверьте выбранные объекты. Папки будут перемещены со всем содержимым.</p>
 ${stats([['Объектов',plan.Items.length],['Файлов',num(plan.Files)],['Логический размер',size(plan.Bytes,2)]])}
 ${reviewed?`<p>После очистки Корзины освободится примерно <b>${size(plan.Estimated,2)}</b>. Перед переносом Pulse повторно проверит данные. Оригиналы копий останутся на месте.</p>`:''}
 <div class="plan">${audit.Marks.filter(m=>plan.Items.some(v=>pathWithin(v.Path,m.Path)||pathWithin(m.Path,v.Path))).map(m=>`<div>${levelTag(m.Level)} <b>${esc(short(m.Path))}</b><small>${esc(m.Reason)} ${esc(m.Restore)}</small></div>`).join('')}${plan.Items.map(v=>`<div><b>${esc(short(v.Path))} · ${size(v.Bytes)}</b><small>${esc(v.Path)}</small></div>`).join('')}</div>
 <p class="note">Место освободится после очистки корзины Windows.${warnings} Если отмените действие, файлы останутся на месте.</p>
 <div class="row wrap">${btn('close','Отмена')}${btn('commit','Перенести в корзину','trash','','btn danger')}</div>`)
}
async function commit(button){
 if(moving||!activeTicket)return
 const token=activeTicket;activeTicket='';moving=true
 button.disabled=true;button.textContent='Перенос…'
 try{
  await api('recycle',{Ticket:token})
  selection.clear();chosen.clear();await loadAudit(true)
  modal('Перенесено в корзину',`<p>Размеры папок обновятся после пересчёта. Восстановить объекты можно через корзину Windows.</p><div class="row">${btn('bin','Открыть корзину','trash')}${btn('close','Готово','','','btn main')}</div>`)
 }catch(err){
  modal('Проверьте состояние файлов',`<p>${esc(err.message)}</p><p>Часть объектов могла переместиться. Проверьте корзину перед новой попыткой.</p>${btn('bin','Открыть корзину','trash')}`)
 }finally{moving=false;poll()}
}
function refreshPicks(){
 document.querySelectorAll('.pickbar').forEach(t=>t.outerHTML=pickBar())
 document.querySelectorAll('[data-pick]').forEach(t=>t.checked=selection.has(t.dataset.pick))
}
document.addEventListener('change',e=>{
 const p=e.target.dataset.pick
 if(!p)return
 const t=getItem(p)
 if(e.target.checked&&t&&selection.size<50)selection.set(p,t)
 else if(!e.target.checked)selection.delete(p)
 else toast('Можно выбрать до 50 объектов')
 refreshPicks()
})

function section(title,meta,buttons,content,note=''){
 return `<section class="panel"><div class="head"><h2>${title}</h2><span class="small">${esc(meta)}</span></div>${buttons?tabs('mode',buttons,mode):''}${content}${note?`<p class="desc">${esc(note)}</p>`:''}</section>`
}
function spaceSize(s){
 return s.Skipped?(s.Bytes?'≥ '+size(s.Bytes):'—'):size(s.Bytes)
}
function projectSize(p){
 if(!p.space)return '—'
 if(p.space.Skipped||p.linked.some(s=>s.Skipped)||L.Status.Scanning&&!L.Status.Scanned)return p.bytes?'≥ '+size(p.bytes):'…'
 return size(p.bytes)
}
function projectRows(){
 const projects=[...C.Roots,...C.Custom.filter(r=>!C.Roots.some(root=>samePath(root,r)))].map(root=>{
  const g=L.Groups.find(g=>g.Root===root&&g.Kind==='project')
  const space=C.Spaces.find(s=>samePath(s.Path,root))
  const linked=C.Spaces.filter(s=>s!==space&&samePath(s.Owner,root))
  const chats=C.Chats.filter(c=>samePath(c.Root,root))
  return {root,g,space,chats,linked,unavailable:!C.Roots.some(r=>samePath(root,r)),bytes:(space?.Bytes||0)+sum(linked),ram:g?.RAM||0,pinned:C.Custom.some(p=>samePath(root,p))}
 })
 return projects.sort((a,b)=>b.ram-a.ram||b.bytes-a.bytes)
}
const samePath=(a,b)=>!!a&&!!b&&a.toLowerCase()===b.toLowerCase()
function folders(){
 const list=projectRows(),active=list.filter(p=>p.g)
 const rows=list.filter(p=>find(p.root,...p.chats.map(c=>c.Name))&&(mode==='all'||(mode==='active'?p.g:p.pinned)))
 return stats([['Папок проектов',list.length],['С процессами',active.length],['Наблюдение за файлами',L.Status.Watch]])+
 section('Папки проектов',rows.length+' в списке',{all:'Все',active:'Сейчас работают',pinned:'Закреплённые'},
 table([['Проект'],['Чаты','num'],['Процессы','num'],['RAM','num'],['На диске','num'],['Кэш','num']],rows.map(p=>`${tr('project',p.root)}<td>${tileCell('project',short(p.root),p.unavailable?'Недоступно · '+p.root:p.linked.length?'С учётом связанных папок · '+p.linked.length:p.root)}</td><td class="num">${p.chats.length}</td><td class="num">${p.g?badge(p.g.Count,'good'):'—'}</td>${ram(p.ram,list[0]?.ram,'project')}<td class="num">${projectSize(p)}</td><td class="num">${p.space?size(p.space.Cache+sum(p.linked,'Cache')):'—'}</td></tr>`)),
 'Папки определены по рабочим каталогам Codex. Размеры внешних баз данных смотрите в разделе «На диске».')
}
let ordering='RAM'
function processes(){
 const list=L.Procs.filter(p=>(mode==='all'||(mode==='dev'?p.Kind!=='other':p.Kind===mode))&&find(p.Name,p.PID,p.Group,p.Root,p.Hint,p.Label,processCaption(p)))
 list.sort((a,b)=>b[ordering]-a[ordering])
 const maxRAM=Math.max(...list.map(p=>p.RAM))
 return stats([['Процессов Windows',L.Procs.length],['Codex и MCP',size(L.Codex+L.MCP)],['Проекты',size(L.Projects)]])+
 section('Процессы',list.length+' в списке',{all:'Весь ПК',dev:'Codex и проекты',project:'Проекты',mcp:'MCP',other:'Остальные'},
 table([['Процесс'],['PID'],['Группа'],['RAM','num'],['CPU','num'],['Чтение I/O','num'],['Запись I/O','num']],list.map(p=>`${tr('process',p.ID)}<td>${tileCell(p.Kind,p.Label||(p.Launcher?'npx · запуск '+p.Group:p.Hint),p.Hint===p.Name?processCaption(p):p.Name)}</td><td>${p.PID}</td><td><span class="ellipsis">${esc(p.Group)}</span><small>${esc(p.Reason)}</small></td>${ram(p.RAM,maxRAM,p.Kind)}<td class="num">${p.CPU.toFixed(1)} %</td><td class="num">${size(p.ReadRate)}/с</td><td class="num">${size(p.WriteRate)}/с</td></tr>`)),
 'Выберите процесс, чтобы дать ему название и указать проект. Счётчики I/O включают сеть и каналы связи.')
}
function chats(){
 const chatMax=Math.max(...C.Chats.map(t=>t.Bytes))
 const list=C.Chats.filter(c=>find(c.Name,c.Root,c.ID)&&(mode!=='archive'||c.Archived)).sort((a,b)=>mode==='large'?b.Bytes-a.Bytes:b.Updated-a.Updated)
 return stats([['Основных чатов',C.Chats.length],['Дочерних агентов',sum(C.Chats,'Agents')],['Файлы чатов',size(sum(C.Chats))]])+
 section('История Codex',list.length+' в списке',{large:'По размеру',recent:'По дате',archive:'В архиве'},
 table([['Чат'],['Рабочая папка'],['Агенты','num'],['На диске','num'],['Обновление','num']],list.map(c=>`${tr('chat',c.ID)}<td>${tileCell('codex',c.Name,c.Archived?'Архив':c.ID.slice(0,8),'chat')}</td><td><span class="ellipsis" title="${attr(c.Root)}">${esc(short(c.Root))}</span></td><td class="num">${c.Agents}</td>${ram(c.Bytes,chatMax,'codex')}<td class="num">${stamp(c.Updated,true)}</td></tr>`)),
 'Учтены локальные файлы чата и его агентов, включая сжатые. Эти байты уже входят в объём на диске. Общая база истории и RAM Codex не делятся между чатами.')
}
function disk(){
 const all=C.Spaces
 const list=all.filter(s=>find(s.Name,s.Path,short(s.Owner),...describeSpace(s),...(s.Top||[]).map(t=>t.Path))&&(mode==='all'||(mode==='cache'?s.Cache>0:s.Kind===mode))).sort((a,b)=>mode==='cache'?b.Cache-a.Cache:b.Bytes-a.Bytes)
 const cap=Math.max(...list.map(t=>t.Bytes))
 return stats([['Учтено на диске',size(sum(all))],['Кэш',size(sum(all,'Cache'))],['Файлов',num(sum(all,'Files'))]])+
 section('Хранилище',L.Status.Scanning?'Идёт подсчёт…':stamp(L.Status.Scanned,true),{all:'Всё',cache:'С кэшем',project:'Проекты',codex:'Codex',desktop:'Приложения',external:'Внешние данные'},
 table([['Расположение'],['Всего','num'],['Данные','num'],['Журналы','num'],['Кэш','num'],['Зависимости','num'],['Файлы','num']],list.map(s=>`${tr('space',s.Path)}<td>${decorate(...describeSpace(s))}</td>${s.Skipped?'<td class="num">'+spaceSize(s)+'</td>':ram(s.Bytes,cap,s.Kind)}${['Data','Logs','Cache','Deps'].map(f=>`<td class="num">${s[f]?size(s[f]):'—'}</td>`).join('')}<td class="num">${num(s.Files)}</td></tr>`),L.Status.Scanning?'Подсчёт файлов в фоне…':'Нет совпадений'),
 'Логический размер по папкам, без переходов по ссылкам. Пропущено объектов или веток — '+num(sum(all,'Skipped'))+'. Выберите папку, чтобы увидеть крупнейшие файлы. Поиск учитывает до 10 крупнейших файлов в каждой папке.')
}
function extensions(){
 const servers=C.Servers.slice()
 const active=L.Groups.filter(g=>g.Kind==='mcp')
 for(const g of active)if(!servers.some(s=>s.Name.toLowerCase()===g.Name.toLowerCase()))servers.push({Name:g.Name})
 const list=(mode==='servers'?servers:C.Skills).filter(s=>find(s.Name,s.Kind,s.Path))
 const rows=list.map(s=>{
  if(mode==='skills')return `${tr('skill',C.Skills.indexOf(s))}<td>${tileCell('project',s.Name,s.Kind,'box')}</td><td><span class="ellipsis" title="${attr(s.Path)}">${esc(s.Path)}</span></td><td class="num">${size(s.Bytes)}</td><td>${s.Enabled?'Найден':'Отключён'}</td></tr>`
  const g=active.find(g=>g.Name.toLowerCase()===s.Name.toLowerCase())
  const state=s.Enabled===undefined?'Вне списка':s.Enabled?'Включён':'Отключён'
  return `${g?tr('group',L.Groups.indexOf(g)):'<tr>'}<td>${tileCell('mcp',s.Name,state)}</td><td>${g?badge('Есть процессы','good'):badge('Не определено')}</td><td class="num">${g?family(g).chains:"—"}</td><td class="num">${g?size(family(g).ram):"—"}</td><td class="num">${g?.Count||'—'}</td><td class="num">${g?size(g.RAM):'—'}</td></tr>`
 })
 return (mode==='servers'?guardCard():'')+stats([['MCP в настройках',C.Servers.length],['RAM процессов MCP',size(L.MCP)],['Установлено SKILL.md',C.Skills.length]])+
 section('Расширения Codex',list.length+' в списке',{servers:'Серверы MCP',skills:'Навыки'},
 table(mode==='servers'?[['Сервер'],['Обнаружение'],['Запуски','num'],['Оболочки','num'],['PID','num'],['RAM','num']]:[['Навык'],['Папка'],['SKILL.md','num'],['Статус']],rows),
 mode==='servers'?'Один запуск может включать сервер, npx, cmd и консоль. Столбец «Оболочки» показывает их вклад без самого сервера. Независимые сеансы учитываются отдельно. Pulse входит в группу монитора.':'Файлы SKILL.md по источникам и версиям. Отдельная память навыка не измеряется. Наличие файла не означает, что навык выполнялся.')
}
function filteredEvents(){
 return events.filter(e=>find(e.Name,e.Group,e.PID,e.Detail)&&(mode==='all'||(mode==='proc'?['start','exit','link','tag','ram','guard'].includes(e.Kind):['file','growth','recycle'].includes(e.Kind))))
}
function log(){
 const rows=filteredEvents()
 return section('Журнал событий',rows.length+' записей',{all:'Все',proc:'Процессы',file:'Файлы и данные'},eventList(rows,true),
 'Последние 500 событий. За каждые 6 секунд показано до 4 имён на папку и сводка остальных изменений. В активных и закреплённых папках отслеживаются имена файлов. Связь между конкретным PID и файлом не устанавливается.')
}
function render(){
 if(!L?.At)return
 if(page==='settings'){
  if(!$('#body #monitorSettings'))showMonitoring()
  return
 }
 const active=document.activeElement,focus=active?.closest('#body')?[active.dataset.act,active.dataset.value]:null
 const approved=active?.dataset.approved
 const left=$('.list')?.scrollLeft
 $('#body').innerHTML=({home:overview,defense:defenseView,review:auditView,clean:cleanup,folder:folders,proc:processes,chat:chats,disk:driveView,plug:extensions,log})[page]()
 if(left&&$('.list'))$('.list').scrollLeft=left
 if(approved){
  Array.from(document.querySelectorAll('[data-approved]')).find(el=>el.dataset.approved===approved)?.focus({preventScroll:true})
 }else if(focus){
  const found=[...document.querySelectorAll('#body [data-act]')].find(t=>t.dataset.act===focus[0]&&t.dataset.value===focus[1])
  found?.focus({preventScroll:true})
 }
 const plot=$('.plot')
 if(plot)plot.onpointermove=e=>{
  const ratio=(e.clientX-plot.getBoundingClientRect().left)/plot.clientWidth
  const target=chartFrom+chartSpan*ratio
  const p=plotData.reduce((a,b)=>Math.abs(a.At-target)<Math.abs(b.At-target)?a:b)
  let label=plot.querySelector('.tip')
  if(!label){label=document.createElement('span');label.className='tip';plot.appendChild(label);plot.onpointerleave=()=>label.remove()}
  label.textContent=Math.abs(target-p.At)>125?'Нет замера':stamp(p.At)+' · '+size(p[metric]);label.style.left=Math.max(0,Math.min(e.clientX-plot.getBoundingClientRect().left-60,plot.clientWidth-label.offsetWidth))+'px'
 }
}


function modal(title,body){
 $('#inside').innerHTML=`<div class="head"><h2 id="modalHeading">${esc(title)}</h2><button class="close" data-act="close" aria-label="Закрыть">${icon('close')}</button></div>`+body
 if(!$('#modal').open)$('#modal').showModal()
 $('#modal').scrollTop=0
}
function pathBlock(path){
 return `<div class="path">${esc(path)}<button data-act="copy" data-value="${attr(path)}" title="Скопировать путь">${icon('copy')}</button></div>`
}
function processList(list){
 return list.map(p=>`<button class="selector" data-act="process" data-value="${attr(p.ID)}"><span>${esc(p.Label||(p.Launcher?'npx · запуск '+p.Group:p.Hint))}<small>PID ${p.PID} · ${esc(p.Reason)}</small></span><span>${size(p.RAM)}</span></button>`).join('')
}
function showProcess(p){
 if(!p){modal('Процесс завершён','<p>В текущем снимке этого PID уже нет.</p>');return}
 modal(p.Label||(p.Launcher?'npx · запуск '+p.Group:p.Hint),`<p>${esc(processCaption(p))}</p><p>${esc(p.Name)} · PID ${p.PID} · родитель ${p.Parent} · запущен ${stamp(p.Started,true)}</p>
 ${stats([['Частная RAM',size(p.RAM)],['Пик за наблюдение',size(p.Peak)],['Запись I/O',size(p.WriteRate)+'/с']])}
 <p>${esc(p.Group)} · ${esc(p.Reason)} · снимок в ${stamp(L.At)}</p>
 ${p.Root?pathBlock(p.Root):''}<p>С начала работы процесса Windows учла ${size(p.Written)} записи I/O, включая сеть и каналы связи.</p>
 <h3>Привязать процесс к проекту</h3>
 <label>Папка<select id="root"><option value="">Выберите папку проекта</option>${C.Roots.map(r=>`<option value="${attr(r)}" ${r===p.Root?'selected':''}>${esc(r)}</option>`).join('')}</select></label>
 <label>Название процесса<input id="label" maxlength="72" placeholder="Например, сборка проекта" value="${attr(p.Label)}"></label>
 <p>Метка действует до завершения процесса или перезапуска монитора.</p><div class="row">${btn('tag','Сохранить','',p.ID,'btn main')}${p.Reason==='Метка пользователя'?btn('untag','Снять метку','',p.ID):''}</div>`)
}
function showProject(root){
 const p=projectRows().find(p=>samePath(p.root,root))
 if(!p){toast('Папка недоступна');return}
 const apps=L.Procs.filter(pr=>pr.Root===root)
 const extras=C.Spaces.filter(s=>s.Kind==='desktop'&&!p.linked.includes(s)&&short(s.Path).toLowerCase()===short(root).toLowerCase())
 modal(short(root),pathBlock(root)+((L.Status.Scanning||p.space?.Skipped||p.linked.some(s=>s.Skipped))?'<p class="note">Размеры могут быть неполными. Обновлённые данные появятся при повторном открытии карточки после подсчёта.</p>':'')+stats([['Память',size(p.ram)],['На диске',projectSize(p)],['Чаты',p.chats.length]])+
 btn(p.pinned?'unpin':'pin',p.pinned?'Снять закрепление':'Наблюдать за файлами постоянно',p.pinned?'close':'plus',root)+
 '<h3>Процессы</h3>'+(processList(apps)||'<p>Связанных процессов сейчас нет.</p>')+
 (p.linked.length?'<h3>Связанные папки · входят в общий размер проекта</h3>'+p.linked.map(s=>`<button class="selector" data-act="space" data-value="${attr(s.Path)}"><span>${esc(describeSpace(s)[1])}<small>${esc(s.Path)}</small></span><span>${spaceSize(s)}</span></button>`).join(''):'')+
 (extras.length?'<h3>Другие папки с таким же именем</h3>'+extras.map(s=>btn('space',s.Name+' · '+size(s.Bytes),'disk',s.Path)).join(''):'')+
 (p.chats.length?'<h3>Чаты по рабочей папке</h3>'+p.chats.map(c=>`<button class="selector" data-act="chat" data-value="${attr(c.ID)}"><span>${esc(c.Name)}</span><span>${size(c.Bytes)}</span></button>`).join(''):'')+
 '<h3>Файлы проекта</h3>'+spaceBody(p.space))
}
function showChat(c){
 if(!c)return
 modal(c.Name,stats([['Файлы чата',size(c.Bytes)],['Агенты',c.Agents],['Обновление',stamp(c.Updated,true)]])+pathBlock(c.Root)+
 '<p>Здесь учтены сжатые файлы и дочерние ветки чата. Чат может работать с другими папками. Привязка по рабочему каталогу не доказывает, что конкретный чат запустил процесс.</p>'+
 (C.Roots.some(r=>samePath(r,c.Root))?btn('project','Открыть проект','folder',c.Root):'')+'<h3>Идентификатор чата</h3>'+pathBlock(c.ID))
}
function showAbout(){
 modal('Pulse · локальный монитор',`
 <p>Частная RAM показывает физические страницы одного процесса без общей памяти. График отражает всю занятую память Windows, включая ядро и общие страницы. Мелкие процессы между замерами могут быть пропущены.</p>
 <h3>Как определяются источники</h3><p>Используются путь скрипта, путь программы, рабочая папка при обнаружении и родительский процесс. MCP распознаётся по имени программы или пакета. Guard отдельно подсчитывает внешние TCP-соединения по процессам без записи адресов.</p>
 <h3>Локальная история</h3><p>Снимки процессов каждые 3 секунды. Сводки памяти и групп хранятся поминутно. Размеры наблюдаемых папок пересчитываются каждые 30 минут. На дисках занятое и свободное место показывает Windows. Папки всех фиксированных локальных дисков с буквами проверяются по очереди при запуске и затем в простое с интервалом от двух часов. Отслеживается до 32 корневых папок, включая проекты и общие каталоги чатов. Общую папку можно подключить через локальный профиль. Файлы .env, каталоги .git и часть зависимостей исключены из журнала изменений.</p>
 <p>Каждый из трёх журналов ограничен двумя файлами примерно по 4 МиБ. Содержимое чатов и полные команды в них не записываются.</p>
 ${pathBlock(L?.Storage||'')}
 <h3>Локальный профиль</h3><p>Для обычной работы достаточно запустить Pulse. Проекты появляются из Codex или через «Проекты» → «Добавить папку». Чтобы связать внешние данные с проектами, подключить общую папку или указать расширения для наблюдения, используйте необязательный файл profile.json в каталоге выше. Изменения применяются при следующем запуске.</p>
 <h3>Доступ из Codex</h3><p>Pulse получает метки важности от Codex через MCP. В «Разборе данных» откройте «Метки» и выберите источник. Удалять файлы через MCP нельзя. Перенос в корзину требует подтверждения в окне приложения.</p>
 <h3>Виджет и оповещения</h3><p>В «Настройках» можно включить монитор на рабочем столе, выбрать показатели, настроить вид и изменить пороги свободного места. Прогноз рассчитывается отдельно для каждого диска. Пороги по умолчанию составляют 5 % ёмкости в пределах от 0,1 до 50 ГиБ.</p>
 <p>В «Настройках» также можно подключить Codex, выключить уведомления Pulse и проверить обновления. Автопроверка обращается к GitHub каждые 30 минут.</p><p>Закрытие окна оставляет сборщик в трее. Для остановки выберите «Завершить мониторинг» в меню значка Pulse.</p>`)
}
async function act(button){
 const {act:a,value:v}=button.dataset
 try{
  switch(a){
   case 'security':await api('security',{});break
   case 'openStartup':await api('startupSettings',{});break
   case 'resolveBrowser':$('#modal').close();PulseShield.resolve();break
   case 'resolveProcesses':$('#modal').close();navigate('proc');break
   case 'covInfo':covInfo();break
   case 'covSetup':guardSetup(v==='disable');break
   case 'covChoice':button.disabled=true;try{await covChoice(v)}finally{button.disabled=false};break
   case 'covDisk':await covDisk(v);break
   case 'covPage':await showCovPage(Number(v));break
   case 'covRescan':await api('volumes',{Path:v});$('#modal').close();toast('Запущен повторный обход '+letter(v));break
   case 'compareFiles':await compareFiles(button,v);break
   case 'defenseHelp':defenseHelp();break
   case 'defenseItem':defenseItem(v);break
   case 'defenseAck':await defenseAck(v);break
   case 'monitoring':navigate('settings');$('#monitorSettings')?.scrollIntoView({block:'start'});break
   case 'allMarks':navigate('review');auditPage='labels';reviewScope='all';render();break
   case 'openAudit':navigate('review');reviewScope='all';auditPage=v==='analysis'?'analysis':'safe';render();break
   case 'auditPage':
    if(v==='labels'&&auditPage!=='labels'){resetMarkFilters()}
    auditPage=v;chosen.clear();filter='';if($('#query'))$('#query').value='';render();break
   case 'priority':auditSorted=v;markLimit=100;render();break
   case 'markSource':markSource=v;markLimit=100;render();break
   case 'moreLabels':markLimit+=100;render();break
   case 'pickAudit':selectApproved();break
   case 'proof':proofDetails(v);break
   case 'importance':importanceForm(v);break
   case 'auditDetails':importanceForm(v,true);break
   case 'writeMark':await saveImportance(v);break
   case 'confirmUnmark':modal('Снять метку?',pathBlock(v)+'<p>Метка будет удалена из Pulse. Сам файл или папка останется на месте.</p>'+btn('close','Отмена')+btn('unmark','Снять метку','',v));break
   case 'unmark':await saveImportance(v,true);break
   case 'recheck':await api('review',{});await loadAudit(true);chosen.clear();render();break
   case 'oneAudit':case 'auditPreview':button.disabled=true;try{await preview(a==='oneAudit'?[v]:[...chosen],true)}finally{button.disabled=false};break
   case 'scope':
    diskScope=v;volumeTab=device()?'drive':'folders';filter='';if($('#query'))$('#query').value='';if(page==='disk')mode='all';render();break
   case 'trackedPage':diskScope='tracked';volumeTab='folders';navigate('disk');break
   case 'driveScan':button.disabled=true;try{await api('volumes',{Path:v});await loadVolumes(true);render()}finally{button.disabled=false};break
   case 'driveItem':showDriveItem(v);break
   case 'setGuard':button.disabled=true;try{await api('guard',{Enabled:v==='on'});await poll()}finally{button.disabled=false};break
   case 'clearView':navigate('clean');mode='cache';render();break
   case 'volume':volumeTab=v;render();break
   case 'limit':selection.clear();threshold=Number(v)*1024**3;render();break
   case 'preview':button.disabled=true;try{await preview([...selection.keys()])}finally{button.disabled=false};break
   case 'commit':await commit(button);break
   case 'reset':selection.clear();refreshPicks();break
   case 'reveal':await api('reveal',{Path:v});break
   case 'bin':await api('bin',{});break
   case 'single':button.disabled=true;try{await preview([v])}finally{button.disabled=false};break
   case 'detail':details(v);break
   case 'browse':await browse(v);break
   case 'more':if(browseState)await browse(browseState.Path,+v);break
   case 'page':navigate(v);break
   case 'close':$('#modal').close();break
   case 'about':showAbout();break
   case 'sort':ordering=v;document.querySelectorAll('#bar .tog button').forEach(t=>t.classList.toggle('on',t.dataset.value===v));render();break
   case 'metric':metric=v;render();break
   case 'category':category=v;render();break
   case 'period':period=v;render();break
   case 'mode':selection.clear();mode=v;render();break
   case 'scan':await api('scan',{});toast('Обновляю папки Pulse и каталог Codex');setTimeout(poll,300);break
   case 'group':{
    const g=L.Groups[+v];if(!g)break
    if(g.Kind==='project'){showProject(g.Root);break}
    const list=L.Procs.filter(p=>p.Kind===g.Kind&&p.Group===g.Name)
    modal(g.Name,stats([['RAM',size(g.RAM)],['Процессы',g.Count],['Запись I/O',size(g.WriteRate)+'/с']])+explanation(g)+processList(list));break
   }
   case 'process':showProcess(L.Procs.find(p=>p.ID===v));break
   case 'project':showProject(v);break
   case 'space':{const s=C.Spaces.find(x=>x.Path===v);if(s)modal(describeSpace(s)[1],spaceBody(s));break}
   case 'chat':showChat(C.Chats.find(c=>c.ID===v));break
   case 'skill':{const s=C.Skills[+v];if(s)modal(s.Name,pathBlock(s.Path)+`<p>${esc(s.Kind)} · файл SKILL.md занимает ${size(s.Bytes)}.</p>`);break}
   case 'copy':await navigator.clipboard.writeText(v);button.innerHTML='Скопировано';break
   case 'add':modal('Добавить папку',`<label>Абсолютный путь к проекту<input id="folder" placeholder="Полный путь к папке проекта" autocomplete="off"></label><p>Подойдёт отдельная локальная папка проекта. Pulse учтёт файлы, свяжет процессы по пути и будет следить за изменениями, даже когда процессы завершатся.</p>${btn('pin','Добавить','plus','','btn main')}`);break
   case 'pin':case 'unpin':
    await api('folder',{Root:v||$('#folder').value,Remove:a==='unpin'});$('#modal').close();toast('Список обновится после пересчёта');setTimeout(poll,250);break
   case 'tag':case 'untag':
    if(a==='tag'&&!$('#root').value)throw Error('Сначала добавьте папку проекта')
    await api('tag',{ID:v,Root:a==='tag'?$('#root').value:'',Label:$('#label').value});$('#modal').close();toast('Привязка обновится при следующем замере');break
   case 'export':{
    const url=URL.createObjectURL(new Blob([JSON.stringify(filteredEvents(),null,2)],{type:'application/json'}))
    const link=document.createElement('a');link.href=url;link.download='Pulse-'+L.At+'.json';link.click();setTimeout(()=>URL.revokeObjectURL(url),2000);break
   }
  }
 }catch(e){
  if($('#modal').open){let error=$('#error');if(!error){error=document.createElement('p');error.id='error';error.className='note';$('#inside').appendChild(error)}error.textContent=e.message}
  else toast(e.message)
 }
}
async function poll(){
 if(busy)return
 busy=true
 try{
  const previousSettings=monitoringRevision
  const fresh=await api('live')
  const lastAudit=audit
  await loadAudit()
  const auditChanged=audit.MarkRevision!==lastAudit.MarkRevision||audit.At!==lastAudit.At||audit.Eligible!==lastAudit.Eligible||audit.Error!==lastAudit.Error||audit.Scanning!==lastAudit.Scanning
  if(['home','disk','review'].includes(page))await loadVolumes()
  const s=fresh.Status
  const changed=revision!==s.Revision
  if(changed){
   const index=await api('catalog')
   for(const k in C)C[k]=index[k]||[]
   revision=s.Revision
  }
  if(page==='log')events=(await api('events')||[]).reverse()
  if(page==='defense')await loadDefense()
  else if(!cov)await loadCoverage()
  guardBanner(fresh.Defense)
  for(const field of ['Groups','Procs','History','Events'])fresh[field]??=[]
  if(monitoringRevision!==previousSettings)fresh.Monitoring=L?.Monitoring
  L=fresh
  updateMonitoring(fresh.Monitoring)
  $('#status').innerHTML=`<i class="led"></i>${stamp(L.At)} · 3 с`
  $('#foot').textContent='Pulse · '+size(L.Self)
  $('#refresh').disabled=s.Scanning
  const warnings=[drives.Error,fresh.Monitoring?.ProfileIssue,s.LiveError,s.LogError,...C.Issues].filter(Boolean)
  if(s.Scanning&&page!=='home'&&page!=='plug'&&!(page==='disk'&&device()))warnings.push('Папки Pulse · '+s.Done+' из '+(s.Total||'…')+' · '+s.Name)
  $('#alert').hidden=!warnings.length;$('#alert').textContent=warnings.join(' · ')
  const livePage=(page==='clean'&&auditChanged)||(page==='review'&&(auditPage!=='labels'||auditChanged))||['home','folder','proc','log','disk'].includes(page)||(page==='plug'&&mode==='servers')
  if(document.activeElement?.id!=='reviewScope'&&!$('#modal').open&&(changed||livePage||page==='defense'||!$('#body .panel,#body .glass')))render()
  maybeGuardSetup()
 }catch(e){
  $('#status').innerHTML='<i class="led off"></i>Нет связи'
  $('#alert').hidden=false;$('#alert').textContent='Обновление приостановлено. Откройте Pulse через меню в трее. '+e.message
 }finally{busy=false}
}
document.addEventListener('click',e=>{if(moving)return;const b=e.target.closest('[data-act]');if(b)act(b)})
document.addEventListener('keydown',e=>{if(e.target.matches('tr[data-act]')&&['Enter',' '].includes(e.key)){e.preventDefault();act(e.target)}})
$('#modal').addEventListener('click',e=>{if(!moving&&e.target===$('#modal'))$('#modal').close()})
$('#modal').addEventListener('close',()=>{if(page!=='clean'||browseState)selection.clear();shownItems=[];browseState=null;activeTicket='';render();poll()})
document.addEventListener('visibilitychange',()=>{if(!document.hidden)poll()})
$('#modal').addEventListener('cancel',e=>{if(moving)e.preventDefault()})
PulseShield.start(api,true);PulseSettings.start(api,true);renderNav();poll();setInterval(()=>{if(!document.hidden)poll()},3000)
