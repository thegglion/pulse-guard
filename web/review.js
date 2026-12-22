'use strict'
let editingMark, audit={Candidates:[],Marks:[],Scanning:true},auditPage='safe',reviewScope='all',auditSorted='all',auditTick=0
const chosen=new Set()
const priorityMap={keep:'Хранить',review:'Проверить',rebuildable:'Пересоздаётся',temporary:'Временное'}
const markSources={all:'Все источники',MCP:'Codex · MCP','Авто':'Авто','Обмен':'Общая папка',Pulse:'Вручную'}
let markSource='all',markLimit=100
function resetMarkFilters(){markSource='all';auditSorted='all';markLimit=100}
function markOrigin(m){
 const style=m.Source==='Обмен'?'fromShare':m.Source==='Авто'?'fromAuto':''
 return badge(markSources[m.Source]||m.Source,style)
}
const levelTag=l=>`<span class="importance ${attr(l)}">${esc(priorityMap[l]||l)}</span>`
const pathWithin=(p,root)=>!!root&&!!p&&(samePath(p,root)||p.toLowerCase().startsWith(root.toLowerCase()+'\\'))
const protectedByMark=p=>audit.Marks.some(m=>m.Level==='keep'&&(pathWithin(p,m.Path)||pathWithin(m.Path,p)))
const getMark=p=>audit.Marks.find(m=>samePath(p,m.Path))
const fileMark=p=>getMark(p)||audit.Marks.filter(m=>pathWithin(p,m.Path)).sort((a,b)=>b.Path.length-a.Path.length)[0]
const estimate=(n)=>audit.At?size(n,2):audit.Error?'Нет данных':'Проверка…'
function normalizeAudit(r){
 audit={...r,Marks:r.Marks||[],Candidates:r.Candidates||[]}
 for(const p of selection.keys())if(protectedByMark(p))selection.delete(p)
 for(const p of chosen)if(!audit.Candidates.some(t=>t.Path===p))chosen.delete(p)
}
async function loadAudit(force=false){
 if(!force&&Date.now()-auditTick<2500)return
 try{normalizeAudit(await api('review'));auditTick=Date.now()}
 catch(e){audit={Candidates:[],Marks:audit.Marks,Error:'Не удалось получить результаты анализа'};chosen.clear()}
}
function ownerOf(path){
 let nearest
 for(const s of C.Spaces){
  if((!nearest||s.Path.length>nearest.Path.length)&&pathWithin(path,s.Path))nearest=s
 }
 return nearest?.Owner||nearest?.Path||path
}
function inReviewScope(path){
 if(reviewScope==='all')return true
 if(reviewScope.length===2)return letter(path)===reviewScope
 return samePath(ownerOf(path),reviewScope)
}
function reviewMenu(){
 const diskNames=new Set([...drives.Disks,...C.Spaces,...audit.Marks].map(x=>letter(x.Path)))
 const byRoot=new Map()
 for(const s of C.Spaces){
  if(s.Kind!=='project'&&s.Kind!=='external')continue
  const path=s.Owner||s.Path
  byRoot.set(path.toLowerCase(),path)
 }
 const roots=[...byRoot.values()].sort((a,b)=>short(a).localeCompare(short(b)))
 const option=(v,label)=>`<option value="${attr(v)}" ${v===reviewScope?'selected':''}>${esc(label)}</option>`
 if(reviewScope!=='all'&&!diskNames.has(reviewScope)&&!roots.includes(reviewScope)){reviewScope='all';chosen.clear()}
 return `<select id="reviewScope" aria-label="Область разбора данных">
 ${option('all','Все проекты и диски')}
 <optgroup label="Диски">${[...diskNames].sort().map(k=>option(k,'Диск '+k)).join('')}</optgroup>
 <optgroup label="Проекты и папки">${roots.map(p=>option(p,short(p)+' · '+p)).join('')}</optgroup></select>`
}
document.addEventListener('change',e=>{
 if(e.target.id!=='reviewScope')return
 reviewScope=e.target.value
 chosen.clear();markLimit=100;render()
})
function groupsForReview(){
 return audit.Candidates.filter(t=>inReviewScope(t.Path))
}
function guideButton(p){
 const m=fileMark(p)
 const s=C.Spaces.find(x=>['project','external'].includes(x.Kind)&&pathWithin(p,x.Path))
 if(!s)return ''
 return `${m?levelTag(m.Level):''}${btn('importance',getMark(p)?'Изменить важность':'Задать важность','tag',p)}`
}
function auditView(){
 const menu=reviewMenu(),candidates=groupsForReview(),similar=similarFiles()
 const copies=candidates.filter(t=>t.Kind==='copy'),caches=candidates.filter(t=>t.Kind==='cache')
 const notes=audit.Marks.filter(m=>inReviewScope(m.Path))
 const busy=audit.Scanning||!audit.At
 const top=`<section class="glass auditTop">
 <div class="between wrap"><div class="row"><h2>Оценка очистки</h2>${badge(busy?'Идёт проверка':stamp(audit.At,true),busy?'':'good')}</div>
 ${menu}</div>
 <div class="auditAmounts">${[['После очистки Корзины',candidates],['Проверенные копии',copies],['Восстановимый кэш',caches]].map(([k,a])=>`<div><small>${k}</small><b>${estimate(sum(a,'Allocated'))}</b></div>`).join('')}</div>
 <p>В оценку входят проверенный кэш и подтверждённые копии старше суток. Пары файлов задаются в локальном профиле. Активные и защищённые данные исключены.</p></section>`
 const info=audit.Error||[audit.Partial&&!busy?'Проверена часть данных. В оценке только подтверждённые объекты.':'',audit.Held&&reviewScope==='all'?'Временно исключено по активности или меткам · '+audit.Held:''].filter(Boolean).join(' ')
 return top+(info?`<p class="note">${esc(info)}</p>`:'')+
 `<div class="reviewBar">${tabs('auditPage',{safe:'К очистке · '+candidates.length,analysis:'По папкам',similar:'Совпадения · '+similar.length,labels:'Метки · '+notes.length},auditPage,'pills')}${busy?'':btn('recheck','Проверить снова','sync')}</div>`+
 (auditPage==='safe'?proposalList(candidates):auditPage==='labels'?markTable(notes):auditPage==='similar'?similarView(similar):folderAssessment())
}
function proposalList(items){
 const rows=items.filter(t=>find(t.Path,t.Original,t.Reason,t.Project))
 const marked=rows.filter(t=>chosen.has(t.Path))
 const selectAll=marked.length===Math.min(rows.length,50)&&rows.length>0
 return `<section class="glass cleanTable">
 <div class="head"><h2>Подтверждённые кандидаты</h2>${rows.length?btn('pickAudit',selectAll?'Снять выбор':rows.length>50?'Выбрать 50':'Выбрать все','','', 'link'):''}</div>
 <p class="hint">Нажмите на строку, чтобы увидеть причину и путь оригинала. Перед переносом Pulse проверит файлы повторно.</p>
 ${rows.map(c=>`<div class="itemRow"><label class="choose"><input type="checkbox" data-approved="${attr(c.Path)}" aria-label="Выбрать ${attr(short(c.Path))}" ${chosen.has(c.Path)?'checked':''}></label>
 <button data-act="proof" data-value="${attr(c.Path)}">${decorate(c.Kind==='copy'?'backup':'cache',short(c.Path),c.Project+' · '+letter(c.Path)+' · '+(c.Kind==='copy'?'Совпадение SHA-256 · оригинал остаётся':c.Reason))}<span class="value">${size(c.Allocated,2)}</span>${icon('right')}</button>
 <button class="reveal" title="Показать в Проводнике" data-act="reveal" data-value="${attr(c.Path)}">${icon('folder')}</button></div>`).join('')||empty(audit.Scanning?'Проверяю оригиналы, хэши и кэш…':'Проверенных кандидатов по этому фильтру нет')}
 <div class="pickbar"><b>${marked.length?'Выбрано · '+marked.length+' · ≈ '+size(sum(marked,'Allocated'),2):'Файлы остаются на месте до подтверждения'}</b>
 ${marked.length?btn('auditPreview','Проверить выбор','trash','','btn danger'):btn('page','Ручная очистка','clean','clean')}</div></section>`
}
function proofDetails(path){
 const t=audit.Candidates.find(c=>c.Path===path)
 if(!t)return toast('Обновите список кандидатов')
 modal(short(path),`<p>${esc(t.Reason)}</p>${stats([['На диске',size(t.Allocated,2)],['Файлов',num(t.Files)],['Изменение',stamp(t.Updated,true)]])}
 <h3>Можно перенести в Корзину</h3>${pathBlock(path)}
 ${t.Original?`<h3>Оригинал останется здесь</h3>${pathBlock(t.Original)}
 <p>SHA-256 совпадает у обоих файлов</p><code class="proofHash">${esc(t.SHA)}</code>${btn('reveal','Показать оригинал','folder',t.Original)}`:''}
 <div class="row wrap gapTop">${guideButton(path)}${btn('oneAudit','Проверить перед переносом','trash',path,'btn danger')}</div>`)
}
function folderAssessment(){
 const rows=C.Spaces.filter(s=>inReviewScope(s.Path)&&find(s.Name,s.Path,s.Owner||'')).sort((a,b)=>b.Bytes-a.Bytes)
 const total=sum(rows)
 const details=rows.map(s=>{
  const [type,title]=describeSpace(s)
  const linked=s.Owner&&!samePath(s.Owner,s.Path)
  const mark=fileMark(s.Path)
  const caption=(s.Skipped?'Частично · ':'')+(linked?'Связано с '+short(s.Owner)+' · ':'')+s.Path
  return `${tr('space',s.Path)}<td>${tileCell(type,title,caption)}</td><td class="num">${size(s.Bytes)}</td><td class="num">${size(s.Data)}</td><td class="num">${size(s.Cache)}</td><td class="num">${size(s.Deps)}</td><td>${mark?levelTag(mark.Level):'—'}</td></tr>`
 })
 return `<section class="glass assessment"><div class="head"><div><h2>Папки в учёте Pulse</h2><small>${num(rows.length)} папок · ${num(sum(rows,'Files'))} файлов</small></div><b>${L.Status.Scanning||sum(rows,'Skipped')?'Пока учтено · ':''}${size(total,2)}</b></div>
 <p class="desc">Логический размер по папкам, включая связанные данные. Выберите строку для детализации. Категория файла сама по себе не разрешает очистку.</p>
 ${table([['Папка и расположение'],['Размер','num'],['Данные','num'],['Кэш','num'],['Зависимости','num'],['Метка']],details,'Нет папок в выбранной области')}
 <div class="head">${btn('add','Добавить проект','plus')}${go('Обзор дисков','disk')}</div></section>`
}
function markTable(notes){
 const list=notes.filter(m=>(auditSorted==='all'||m.Level===auditSorted)&&(markSource==='all'||m.Source===markSource)&&find(m.Project,m.Path,m.Level,priorityMap[m.Level],m.Reason,m.Restore,m.Source,markSources[m.Source])).reverse()
 const rows=list.slice(0,markLimit)
 return `<section class="glass"><div class="head wrap"><h2>Важность данных</h2><small>Показано ${num(rows.length)} из ${num(list.length)}</small></div>
 <div class="filters markFilters">
  ${tabs('priority',{all:'Все',...priorityMap},auditSorted,'pills')}
  ${tabs('markSource',Object.fromEntries(Object.entries(markSources).filter(([k])=>k!=='Обмен'||notes.some(m=>m.Source===k))),markSource,'pills')}
 </div>
 <p class="hint">Метка «Хранить» защищает данные от переноса в Корзину через Pulse. «Авто» означает, что Pulse предложил важность. Нажмите на строку, чтобы проверить назначение или изменить метку.</p>
 ${rows.map(m=>`<button class="gradeRow" data-act="importance" data-value="${attr(m.Path)}"><span><strong>${esc(short(m.Path))}</strong><small>${esc(m.Path)}</small><span>${esc(m.Reason)}</span></span><span>${levelTag(m.Level)}<span class="markOrigin">${markOrigin(m)}<small>${stamp(m.At,true)}</small></span></span></button>`).join('')||empty('Метки по этому фильтру не найдены. Проверьте проект, важность и источник.')}
 ${rows.length<list.length?`<div class="moreMarks">${btn('moreLabels','Показать ещё '+num(Math.min(100,list.length-rows.length)))}</div>`:''}</section>`
}
function importanceForm(p,inspectOnly=false){
 const m=getMark(p),i=p&&volumeFind(drives.Disks.find(d=>letter(d.Path)===letter(p)),p)
 if(inspectOnly){
  modal(short(p),pathBlock(p)+(i?stats([['На диске',size(i.Bytes,2)],['Файлов',num(i.Files)],['Пропуски',num(i.Skipped)]]):'')+
  (m?`${levelTag(m.Level)}<p>${esc(m.Reason)}</p><p>${esc(m.Restore)}</p>`:'')+`<div class="row wrap gapTop">${btn('reveal','В Проводнике','folder',p)}${btn('importance',m?'Изменить метку':'Задать важность','tag',p)}</div>`)
  return
 }
 editingMark=JSON.stringify(m)
 modal(m?'Метка · '+(markSources[m.Source]||m.Source):'Важность данных',`${p?pathBlock(p):'<label>Путь к файлу или папке проекта<input id="markPath" placeholder="Абсолютный путь"></label>'}
 <label>Важность<select id="markLevel">${Object.entries(priorityMap).map(([v,n])=>`<option value="${v}" ${(m?.Level||'review')===v?'selected':''}>${n}</option>`).join('')}</select></label>
 <label>Для чего нужны данные<input id="markReason" maxlength="200" value="${attr(m?.Reason||'')}" placeholder="Например, единственная копия исходных данных"></label>
 <label>Как восстановить<input id="markRestore" maxlength="250" value="${attr(m?.Restore||'')}" placeholder="Обязательно для пересоздаваемых данных"></label>
 <p>Метка действует по этому пути, включая вложенные файлы. Уровень «Хранить» запрещает перенос через Pulse. Системная защита сохранится при любой метке.</p>
 <div class="row wrap">${btn('writeMark','Сохранить','',p,'btn main')+btn('close','Отмена')+(m?btn('confirmUnmark','Снять метку','',p):'')}</div>`)
}
async function saveImportance(p,remove=false){
 const data=remove?{Path:p,Level:'remove'}:{Path:p||$('#markPath').value.trim(),Level:$('#markLevel').value,Reason:$('#markReason').value,Restore:$('#markRestore').value}
 if(!p){
  data.Path=data.Path.replaceAll('/','\\')
  await loadAudit(true)
  const existing=getMark(data.Path)
  if(existing){importanceForm(existing.Path);toast('У этого пути уже есть метка. Проверьте её перед изменением.');return}
 }
 if(p)await loadAudit(true)
 if(audit.MarkRevision==null)throw Error('Дождитесь загрузки меток и откройте форму заново')
 if(p&&editingMark!==JSON.stringify(getMark(p)))throw Error('Эта метка изменилась. Откройте её заново перед сохранением.')
 data.Expected=audit.MarkRevision
 await api('mark',data);await loadAudit(true);chosen.clear();selection.clear()
 if(!remove&&page==='review'){auditPage='labels';resetMarkFilters();reviewScope='all';filter='';if($('#query'))$('#query').value=''}
 $('#modal').close();toast(remove?'Метка снята. Файлы на месте.':'Важность сохранена в Pulse')
}
function selectApproved(){
 const rows=groupsForReview().filter(t=>find(t.Path,t.Original,t.Reason,t.Project))
 if(chosen.size===Math.min(50,rows.length))chosen.clear()
 else{chosen.clear();rows.slice(0,50).forEach(t=>chosen.add(t.Path))}
 render()
}
document.addEventListener('change',e=>{
 const p=e.target.dataset.approved
 if(!p)return
 if(e.target.checked&&chosen.size<50)chosen.add(p)
 else if(!e.target.checked)chosen.delete(p)
 else toast('Можно выбрать до 50 объектов')
 render()
})

function similarFiles(){
 return C.Spaces.filter(s=>s.Kind==='project'&&inReviewScope(s.Path)).flatMap(s=>s.Similar||[]).sort((a,b)=>b.Bytes-a.Bytes)
}
function similarView(rows){
 return `<section class="glass assessment"><div class="head"><h2>Одинаковые имена и размеры</h2></div>
 <p class="desc">Сравнение доступно для отдельных форматов данных, архивов и медиа от 256 КиБ до 32 МиБ в пределах одного проекта. Список ограничен. Содержимое проверяется только по нажатию. Совпадения не добавляются к оценке очистки.</p>
 ${rows.filter(p=>find(p.First,p.Second)).map(p=>`<button class="gradeRow" data-act="compareFiles" data-value="${attr(JSON.stringify(p))}">
 <span><strong>${esc(short(p.First))}</strong><small>${esc(p.First)}</small><small>${esc(p.Second)}</small></span><span><b>${size(p.Bytes)}</b><small>Сравнить SHA-256</small></span></button>`).join('')||empty('Совпадений в проверенной выборке нет')}</section>`
}
async function compareFiles(button,value){
 const pair=JSON.parse(value)
 button.disabled=true
 try{
  const result=await api('compare',pair)
  if(page!=='review'||auditPage!=='similar'||$('#modal').open)return
  modal(result.Equal?'Содержимое совпало':'Файлы различаются',`<p>Проверено по SHA-256. У каждого файла может быть своё назначение. Оба файла остаются на месте.</p>
  ${result.Equal?`<code class="proofHash">${esc(result.SHA)}</code>`:''}
  ${[pair.First,pair.Second].map(path=>pathBlock(path)+`<div class="row wrap gapTop">${guideButton(path)}${btn('reveal','В Проводнике','folder',path)}</div>`).join('')}`)
 }finally{button.disabled=false}
}
