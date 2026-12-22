'use strict'
let drives={Disks:[]},diskScope='all',driveUpdated=0
const letter=path=>path.slice(0,2).toUpperCase()
function computer(){
 const all=drives.Disks,ready=all.filter(d=>d.Total>0)
 const Items=all.flatMap(d=>d.Items||[]).sort((a,b)=>b.Bytes-a.Bytes)
 return {All:true,Path:'',Total:sum(ready,'Total'),Used:sum(ready,'Used'),Free:sum(ready,'Free'),Items,
  At:drives.At,Partial:ready.length!==all.length||all.some(d=>d.Partial||!d.At),InProgress:drives.Scanning,
  Measured:all.filter(d=>d.At&&!d.InProgress).length,Missing:all.length-ready.length}
}
const device=()=>diskScope==='all'?computer():drives.Disks.find(d=>letter(d.Path)===diskScope)
const driveLabel=d=>d.All?'Весь компьютер':'Диск '+letter(d.Path)
function scopeTabs(compact=false){
 const options={all:compact?'Все':'Все диски',...Object.fromEntries(drives.Disks.map(d=>[letter(d.Path),compact?letter(d.Path):driveLabel(d)]))}
 options.tracked=compact?'Учёт Pulse':'Папки Pulse'
 return tabs('scope',options,diskScope,'pills')
}
async function loadVolumes(force=false){
 if(!force && Date.now()-driveUpdated<(drives.Scanning?2500:12000))return
 try{
  const v=await api('volumes')
  drives={...v,Disks:v.Disks||[]}
  if(!device()&&diskScope!=='tracked')diskScope='all'
  driveUpdated=Date.now()
 }catch(e){ drives.Error=e.message }
}
const scanningDrive=d=>drives.Scanning&&samePath(drives.Active,d.Path)
const visibleStatus=d=>d.All?(!drives.Disks.length?'Нет доступных локальных дисков':'Папки · '+d.Measured+' из '+drives.Disks.length+(drives.Scanning?' · подсчёт '+letter(drives.Active):'')+(d.Partial?' · неполно':'')+(d.Missing?' · без показаний '+d.Missing:'')):scanningDrive(d)?'Подсчёт · '+num(drives.Progress)+' · '+(short(drives.Current)||letter(d.Path)):d.At?'Папки на '+stamp(d.At,true)+(d.Partial?' · есть пропуски':''):'Папки ещё не считали'
const scanButton=d=>drives.Scanning?badge('Идёт подсчёт '+letter(drives.Active),'good'):btn('driveScan',d.At?'Пересчитать диск':'Посчитать папки','sync',d.Path,'btn main')
const namedLocations={
 'pagefile.sys':['drive','Файл подкачки Windows','pagefile.sys · виртуальная память на диске'],
 'hiberfil.sys':['drive','Гибернация Windows','Сохранённое состояние системы'],
 'codex':['code','Codex','Чаты, проекты, исследования и архивы'],
 'windows':['app','Windows','Файлы операционной системы'],
 'program files':['app','Program Files','Установленные программы'],
 'program files (x86)':['app','Program Files (x86)','Установленные программы'],
 'users':['folder','Users','Файлы и профили пользователей'],
 '$recycle.bin':['logs','Корзина Windows','Файлы, ожидающие окончательного удаления'],
 'system volume information':['drive','Данные тома Windows','Системный каталог с ограниченным доступом']
}
function volumeDescription(t){
 const name=short(t.Path),key=name.toLowerCase()
 if(t.Path.length===name.length+3&&Object.hasOwn(namedLocations,key)){
  return namedLocations[key]
 }
 return t.Dir?['folder',name,num(t.Files)+' файлов']:[describeFile(t)[0],name,describeFile(t)[1]]
}
function scanInfo(d){
 if(d.All)return `<div class="scanCall"><b>${esc(visibleStatus(d))}</b><p>Объёмы показывает Windows. Папки проверяются по очереди в фоне.</p>${go('Открыть диски','disk')}</div>`
 return `<div class="scanCall"><div>${icon('disk')} <b>${esc(d.Error||visibleStatus(d))}</b></div>
 <p>${scanningDrive(d)?'Объём и свободное место уже получены от Windows. Размеры папок появятся после обхода диска.':'Просмотр диска работает только на чтение. Папки проверяются по очереди в фоне.'}</p>${scanButton(d)}</div>`
}
function volumeRank(t,cap){
 const [type,title,sub]=volumeDescription(t)
 const hint=(diskScope==='all'?letter(t.Path)+' · ':'')+(t.Skipped&&!t.Bytes?'Нет доступа или ветка пропущена':sub+(t.Skipped?' · частично':''))
 return `<button class="rankRow" data-act="driveItem" data-value="${attr(t.Path)}">
 ${decorate(type,title,hint)}<span class="value">${t.Skipped&&!t.Bytes?'—':size(t.Bytes)}
 <i class="line"><i style="--c:${types[type][1]};--w:${100*t.Bytes/(cap||1)}%"></i></i></span>${icon('right')}</button>`
}
function allDisksView(d){
 const rows=drives.Disks.map(v=>`${tr('scope',letter(v.Path))}<td>${tileCell('drive',driveLabel(v),v.Error||visibleStatus(v))}</td>
 <td class="num">${v.Total?size(v.Used):'—'}</td><td class="num">${v.Total?size(v.Free):'—'}</td>
 <td class="num">${v.Total?size(v.Total):'—'}</td><td class="num">${v.At?num(v.Skipped):'—'}</td></tr>`)
 const items=d.Items.filter(t=>find(t.Path,...volumeDescription(t)))
 return `<section class="glass diskdetail"><div class="head"><h2>Локальные диски</h2>${go("Покрытие защиты","defense")}${badge(visibleStatus(d),d.Partial?'':'good')}</div>
 ${table([['Диск и проверка папок'],['Занято','num'],['Свободно','num'],['Объём','num'],['Пропуски','num']],rows)}
 <p class="desc">Выберите диск для детализации. Учтены фиксированные диски Windows с буквами. Сетевые папки и съёмные носители исключены. ${d.Missing?'Итоги включают только доступные тома.':''}</p></section>
 <section class="glass diskdetail"><div class="head"><h2>Крупные папки и файлы в корне дисков</h2></div>
 <div class="rank">${items.slice(0,40).map(t=>volumeRank(t,items[0].Bytes)).join('')||empty(drives.Scanning?'Идёт подсчёт папок…':'Подходящих объектов нет')}</div>
 <p class="desc">Просмотр доступен только для чтения. Занятые блоки файлов могут отличаться от общего объёма по показаниям Windows.</p></section>`
}
function driveTable(d){
 if(d.All)return allDisksView(d)
 const items=d.Items||[]
 if(!d.At||!items.length)return scanInfo(d)
 const rows=items.filter(t=>find(t.Path,...volumeDescription(t)))
 const diff=d.Used-d.Allocated
 const extra=d.Allocated-sum(items)
 return `<section class="glass diskdetail">
 <div class="head"><div><h2>Что занимает место на ${letter(d.Path)}</h2><small>${esc(visibleStatus(d))}</small></div>${scanButton(d)}</div>
 ${d.Error?`<p class="note">${esc(d.Error)}</p>`:''}
 <div class="allocation">${items.slice(0,6).map((t,i)=>`<i title="${attr(short(t.Path)+' · '+size(t.Bytes))}" style="width:${100*t.Bytes/Math.max(1,d.Used,d.Allocated)}%;background:${['#b09cff','#67e3ed','#ff89b8','#ffca78','#73ffd2','#829fff'][i]}"></i>`).join('')}</div>
 <p class="hint">По файлам · ${size(d.Allocated)} &nbsp; · &nbsp; ${diff<0?'Превышение оценки':d.InProgress?'Ещё не распределено':'Вне подсчёта'} · ${size(Math.abs(diff))} &nbsp; · &nbsp; ${btn("covDisk","Пропуски · "+num(d.Skipped),"",d.Path,"link")} &nbsp; · &nbsp; Повторные ссылки · ${num(d.Duplicates)}</p>
 <div class="rank">${rows.map(t=>volumeRank(t,items[0].Bytes)).join('')||empty('Совпадений в корне диска нет')}
 ${!filter&&d.More?`<p class="hint">Другие объекты в корне · ${num(d.More)} · ${size(extra)}</p>`:''}</div>
 <p class="desc">Windows сообщает общий объём. Сумма по файлам оценивает занятые блоки. Расхождение возможно из-за служебных записей, закрытых папок, сжатия и изменений во время обхода. Повторные жёсткие ссылки учитываются один раз. В корне показано до 128 объектов, далее до 20 на каждом из двух уровней. «Папки Pulse» показывают отдельный логический подсчёт проектов и приложений.</p>
 </section>`
}
function driveView(){
 const d=device()
 return `<div class="scopebar">${scopeTabs()}<small>${d?'По данным Windows · '+stamp(drives.At):'Логический размер по папкам'}</small></div>`+
 (d?stats([[d.All?'Занято всего':'Занято на '+letter(d.Path),d.Total?size(d.Used):'—'],['Свободно',d.Total?size(d.Free):'—'],[d.All?'Общая ёмкость':'Ёмкость диска',d.Total?size(d.Total):'—']])+driveTable(d):disk())
}
function volumeFind(d,path){
 function seek(rows){
  for(const t of rows||[]){
   if(t.Path===path)return t
   if(path.startsWith(t.Path+'\\')){const found=seek(t.Children);if(found)return found}
  }
 }
 return seek(d?.Items)
}
function showDriveItem(path){
 const d=device(),t=volumeFind(d,path)
 if(!t)return toast('Обновите список диска')
 const owner=C.Spaces.find(s=>samePath(s.Path,path))
 const kids=t.Children||[]
 const up=path.slice(0,path.lastIndexOf('\\'))
 const v=volumeDescription(t)
 modal(v[1],pathBlock(t.Path)+`<p>${esc(v[2])}</p>`+
 stats([[t.Skipped?'Учтено частично':'Занято на диске',t.Skipped&&!t.Bytes?'—':size(t.Bytes,2)],['Файлов',num(t.Files)],['Пропуски',num(t.Skipped)]])+
 `<div class="row wrap">${guideButton(path)}${owner?btn('space','В учёте Pulse · '+spaceSize(owner),'folder',owner.Path):''}
 ${volumeFind(d,up)?btn('driveItem','Выше','folder',up):''}</div>`+
 (kids.length?`<h3>Крупнейшие объекты</h3>${kids.map(c=>volumeRank(c,kids[0].Bytes)).join('')}`:'')+
 (t.More?`<p>Другие объекты · ${num(t.More)} · ${size(t.Bytes-sum(kids))}</p>`:'')+
 `<p>Объём на диске оценён по выделенным блокам. В учёте Pulse указан логический размер файлов. Эти показатели не складываются.</p>`)
}
function guardCard(){
 const g=L.Guard
 if(!g)return ''
 const legacy=L.Procs.filter(p=>p.Kind==='mcp'&&p.Launcher)
 const many=L.Groups.filter(a=>a.Kind==='mcp'&&family(a).chains>1)
 return `<section class="glass guardCard">
 <div class="head"><div class="row">${icon('plug')}<h2>Автоочистка MCP</h2>${badge(g.Enabled?'Включена':g.Available?'Выключена':'Наблюдение',g.Enabled?'good':'')}</div>
 ${g.Available?btn('setGuard',g.Enabled?'Выключить':'Включить','',g.Enabled?'off':'on') : ''}</div>
 <div class="guardStats">${[['Серверов с повторами',many.length],['Процессов отслеживается',g.Watched],['На проверке',g.Pending],['Завершено',g.Stopped]].map(([k,v])=>`<div><small>${k}</small><b>${v}</b></div>`).join('')}</div>
 <p>${g.Available?'Завершение ограничено проверенными запусками из локального списка. После выхода клиента Pulse ждёт '+g.Grace+' с без активности и повторно проверяет процесс.':'Подключения определяются по процессам и настройкам Codex. Без локальных правил безопасного завершения Pulse только наблюдает.'}</p>
 ${legacy.length?`<p class="legacy">Оболочки npx · ${legacy.length} шт. · ${size(sum(legacy,'RAM'))}.</p>`:''}
 ${g.Error?`<p class="legacy">${esc(g.Error)}</p>`:''}
 ${g.Stopped||g.Failed?`<p>RAM перед завершением в сумме · ${size(g.Bytes)}. Не удалось завершить · ${g.Failed}. Счётчики с запуска Pulse. ${go('Журнал','log')}</p>`:''}
 </section>`
}
