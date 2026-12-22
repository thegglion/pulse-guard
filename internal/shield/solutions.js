// Short response plans shared by the Windows and Unix Guard journals.
// Never turn event text, executable names or paths into actions.
window.PulseAdvice=(kind,windows)=>{
 const scan=windows?'В «Безопасности Windows» открой «Защита от вирусов и угроз» и запусти проверку.':'Выбери папку в блоке ClamAV и запусти проверку, если движок доступен.'
 const system=windows?'Открой диспетчер задач и сверь издателя и расположение файла.':'Найди процесс по имени в системном мониторе и проверь его источник.'
 const plans={
  clip:'Останови перевод. Сверь весь вставленный адрес с получателем по независимому каналу. При несовпадении проверь расширения с записью в буфер и отключи незнакомые.',
  wallet:'До выяснения причины не подписывай операции. Сверь версию и издателя с официальным сайтом кошелька. При неожиданном изменении отключи расширение. Проверь разрешения токенов с доверенного устройства. Не удаляй кошелёк без резервной копии.',
  extension:'Открой «Решения» в защите браузера. Найди профиль и идентификатор. Отключи незнакомое расширение и нажми «Проверить результат». Запись в журнале сохранится.',
  browser:'Если ты не запускал установку, закрой подозрительную страницу и не запускай скачанные файлы. Проверь дополнения и недавние загрузки. '+scan,
  network:'Проверь, к какой программе относится соединение. VPN и синхронизация могут работать в фоне. '+system+' Если источник неизвестен, закрой программу штатно и проверь файл антивирусом.',
  startup:(windows?'Открой «Параметры» → «Приложения» → «Автозагрузка».':'Проверь объекты входа macOS или автозапуск приложений Linux.')+' Сверь путь и издателя. Незнакомую запись сначала отключи, сохранив возможность включить её обратно. '+scan,
  av:windows?'Проверь состояние антивируса и журнал защиты. Если обнаружение ещё активно, выбери рекомендованное антивирусом действие. После обработки запусти повторную проверку.':'Проверь, что ClamAV и его базы установлены и обновлены. Выбери папку ниже и повтори сканирование. Ошибка чтения не означает, что файл чист.',
  defender:'Проверь время завершения последней проверки и журнал защиты. Если проверка прервалась, подключи питание и запусти её снова.',
  detection:'Не запускай найденный файл. Проверь совпадение обновлённым антивирусом. Используй карантин доверенного средства защиты и повтори сканирование. Не удаляй единственный экземпляр данных вручную.',
  content:'Не открывай файл. В журнале защиты проверь путь и статус угрозы. Если она активна, примени рекомендованное действие Defender и повтори проверку.',
  restricted:'Проверь подпись и расположение файла через его свойства. Не меняй права системной папки ради проверки. '+scan,
  redirect:'В «Покрытии» открой изменения ссылок. Сравни прежнюю и новую цель. Не переходи по неожиданной ссылке и не удаляй её цель. '+scan,
  script:'Не запускай скрипт. Сверь источник и дату появления. '+scan,
  signature:'Не запускай программу до проверки подписи. Сверь её с версией разработчика и заново загрузи из официального источника при расхождении.',
  reserve:'В разделе «На диске» найди растущие папки. Закрой ненужные программы, проверь метки и резервные копии перед очисткой.',
  guard:'Проверь свободное место и доступ к локальному профилю Pulse. Возобнови наблюдение и убедись, что следующий снимок сохранён.',
  gap:'Проверь, работал ли Pulse в это время и не спал ли компьютер. Включи автозапуск в настройках. Пропущенные события восстановить нельзя.',
  launch:'Уточни, ожидался ли этот запуск. '+system+' Если запуск не знаком, проверь автозагрузку. '+scan
 }
 const load='Сопоставь время события с обновлениями, играми и резервным копированием. '+system+' При повторении в простое проверь автозапуск и выполни антивирусную проверку.'
 return ['load','sustained','return','exit'].includes(kind)?load:plans[kind]||'Сопоставь время записи со своими действиями. '+system+' '+scan
}

window.PulseBrowserPanel=($,refresh)=>{
 const el=(tag,text,cls='')=>{
  const n=document.createElement(tag);n.textContent=text;n.className=cls;return n
 }
 const actions={
  xpi:'Отключи расширение. Его файл совпал с известным образцом. Не запускай его повторно. Проверь устройство антивирусом.',
  known:'Отключи это расширение и сверь ID с опубликованным расследованием. Не устанавливай копию с тем же названием из неизвестного источника.',
  trust:'Не открывай кошелёк этой версии. Отключи дополнение и проверь актуальные инструкции Trust Wallet на другом доверенном устройстве.',
  related:'Сверь ID и разработчика с официальной страницей. Если не узнаёшь дополнение, временно отключи его.',
  copy:'Не вводи фразу восстановления. Сверь ID с магазином по ссылке с официального сайта кошелька. При несовпадении отключи дополнение.',
  finance:'Убери доступ к биржам и кошелькам, которым не нужна эта функция. Если расширение незнакомое, отключи его.',
  debugger:'Отладчик даёт глубокий доступ к вкладкам. Оставляй его только для нужных задач. Если сейчас он не нужен, временно отключи расширение.',
  clipboard:'Менеджеры буфера могут читать и менять скопированное. Отключи ненужные и сверь адрес целиком после вставки.',
  cookies:'Открой сведения о расширении. Выбери доступ «При нажатии» или только нужные сайты. Для кошелька проверь совместимость с этим режимом.',
  native:'Проверь, с какой установленной программой связано дополнение. Если такую программу не устанавливал, отключи дополнение и проверь компьютер.',
  management:'Если не пользуешься менеджером расширений, отключи его. Затем проверь, какие дополнения включены в этом профиле.',
  proxy:'Сверь выбранный VPN или прокси со своим сервисом. Если не узнаёшь его, отключи расширение и проверь системные настройки прокси перед входом в аккаунты.',
  downloads:'Отключи автоматическое открытие загрузок. Если дополнение не нужно для загрузки файлов, отключи его и проверь недавние файлы антивирусом.',
  write:'Ограничь доступ дополнения нужными сайтами. Перед переводом сравни весь вставленный адрес с адресом получателя. Если есть подмена, отключи расширение.',
  network:'Убедись, что это нужный фильтр или сетевой инструмент. Если нет, отключи его и перезапусти браузер.',
  read:'Не копируй секреты, пока не проверишь дополнение. Ограничь доступ сайтами, где оно необходимо, или отключи.',
  package:'Отключи Pulse Guard в браузере. Восстанови проверенную копию кнопкой выше. Затем перезагрузи расширение и страницы.'
 }
 const labels={enabled:'Включено по данным профиля',limited:'Доступ ограничен',disabled:'Отключено в профиле',older:'Прежняя версия',unknown:'Статус не подтверждён'}
 const managers={Chrome:'chrome','Chrome Beta':'chrome',Chromium:'chrome',Edge:'edge',Brave:'brave','Яндекс':'browser',Vivaldi:'vivaldi',Opera:'opera','Opera GX':'opera',Firefox:'about'}
 function address(item){
  if(item.Browser==='Firefox')return 'about:addons'
  const scheme=managers[item.Browser]
  return scheme?scheme+'://extensions/'+(/^[a-p]{32}$/.test(item.ID)&&['chrome','edge','brave'].includes(scheme)?'?id='+item.ID:''):''
 }
 function manager(item){
  const url=address(item)
  const box=el('div','','wpSearch')
  if(!url)return box
  const code=el('code',url)
  const copy=el('button','Скопировать адрес')
  copy.type='button'
  copy.onclick=async()=>{
   try{await navigator.clipboard.writeText(url);copy.textContent='Вставь в адресную строку'}
   catch{copy.textContent='Выдели адрес рядом'}
  }
  box.append(code,copy)
  return box
 }
 let snapshot,waiting,watched,repairPending=false
 const inactive=i=>['older','disabled'].includes(i.State)
 const matches=(a,b)=>a.ID===b.ID&&a.Profile===b.Profile&&a.Browser===b.Browser
 function feedback(message,tone=''){
  const box=$('wpFeedback');box.textContent=message;box.className=tone;box.hidden=false
 }
 function verify(item){
  watched=item
  waiting=snapshot.Revision
  feedback('Сверяю состояние в профиле…')
  refresh(true)
 }
 function result(r){
  if(waiting==null||r.Running||waiting===r.Revision)return
  waiting=null
  if(repairPending){
   repairPending=false
   feedback(r.PackageVerified?'Файлы проверены. Перезагрузи расширение в браузере и обнови вкладки.':'Целостность не подтверждена. Оставь расширение выключенным.',r.PackageVerified?'wpCool':'wpHot')
   return
  }
  if(!watched){
   feedback('Проверка завершена. Опасных совпадений — '+r.High+', замечаний — '+r.Review+', пропущено — '+(r.StatusGaps+r.Skipped)+'.',r.High?'wpHot':'')
   return
  }
  const versions=(r.Items||[]).filter(i=>matches(i,watched))
  const item=versions.find(i=>i.State!=='older')
  if(!item||!item.State||item.State==='unknown'){
   feedback('Не удалось подтвердить результат для «'+watched.Name+'». Сверь статус в менеджере браузера.','wpWarn')
  }else if(item.State==='disabled'){
   feedback('«'+watched.Name+'» отключено в профиле. Файлы могут оставаться на диске.','wpCool')
  }else if(item.Level===2){
   feedback('Опасное совпадение осталось. Отключи «'+item.Name+'» до проверки.','wpHot')
  }else if(item.State==='limited'){
   feedback('Доступ «'+item.Name+'» к сайтам ограничен. Другие разрешения могут сохраниться.','wpWarn')
  }else{
   feedback('«'+item.Name+'» включено. '+(item.Level?'Разрешения требуют проверки.':'Прежнее замечание не обнаружено.'),item.Level?'wpWarn':'')
  }
 }
 function row(i){
  const box=el('div','','wpCell')
  const active=i.Level===2||!inactive(i)
  const title=el('b',i.Name+' '+i.Version,i.Level===2?'wpHot':i.Level&&active?'wpWarn':'')
  box.append(title,el('small',[i.Browser,i.Profile,labels[i.State]||'Статус не подтверждён'].join(' · ')))
  if(i.Reason)box.append(el('p',i.Reason))
  if(i.Level){
   const details=el('details','')
   const summary=el('summary',active?'Что делать':'Почему это в отчёте')
   details.append(summary,el('p',active?actions[i.Risk]||'Проверь издателя и отключи незнакомое дополнение.':'Отключённые и прежние версии не входят в число замечаний. Удалять их файлы вручную не нужно.'))
   if(i.Risk!=='package'){
    details.append(el('small','ID · '+i.ID))
    if(active){
     if(i.Level===2)details.append(el('p','Не подписывай операции. Если вводил секреты или давал разрешения, проверь активы и сеансы с доверенного устройства. Отключение не отзывает выданные права.','wpHot'))
     details.append(el('p','Открой адрес в профиле «'+i.Profile+'» браузера '+i.Browser+'. Сверь ID и издателя. Не удаляй кошелёк без резервной копии.'))
     details.append(manager(i))
     const check=el('button','Проверить результат')
     check.type='button';check.disabled=snapshot.Paused
     check.onclick=()=>verify(i)
     details.append(check)
    }
   }
   box.append(details)
  }else box.append(el('small',i.ID))
  return box
 }
 function connections(r){
  const box=$('wpProfiles')
  box.replaceChildren()
  const records=r.Connections||[]
  for(const entry of records){
   const on=entry.State==='enabled'&&entry.Filter!=='ignored'
   const title={enabled:'Подключено',disabled:'Выключено',limited:'Доступ ограничен',other:'Другая копия',unknown:'Статус не подтверждён',damaged:'Проверь файлы'}[entry.State]
   const detail=el('div','','wpProfile')
   detail.append(el('b',(entry.Filter==='ignored'&&entry.State==='enabled'?'Фильтр отключён':title)+' · '+entry.Browser+' · '+entry.Profile,on?'wpCool':'wpWarn'))
   const filter=entry.Filter==='indexed'?'Правила фильтра зарегистрированы. ':''
   if(on)detail.append(el('small',(filter||'Регистрация правил не подтверждена. ')+'Статус по данным профиля. Проверка вкладки — через значок Pulse Guard.'))
   else{
    const tip={disabled:'Включи Pulse Guard в списке расширений.',limited:'Если нужна проверка на всех вкладках, выбери доступ «На всех сайтах».',other:'Путь отличается от проверенной папки Pulse. Сверь установленную копию.',damaged:'Отключи эту копию до восстановления.'}[entry.State]
    detail.append(el('small',tip||'Проверь переключатель расширения и ошибки в браузере.'),manager(entry))
   }
   box.append(detail)
  }
  if(!records.length)box.append(el('small',r.Paused?'Проверки на паузе':r.At?'Подключение пока не найдено. После установки нажми «Проверить сейчас».':'Проверяю подключение…'))
  if(r.StatusGaps)box.append(el('small','Не удалось проверить часть настроек профилей · '+r.StatusGaps+'. Повтори проверку после сохранения настроек браузером.','wpWarn'))
  $('wpIntegrity').hidden=!r.PackageVerified||!!records.length
  $('wpRepairBox').hidden=!r.PackageProblem
  $('wpRepair').disabled=r.Running||r.Paused
  $('wpExport').dataset.label=records.length?'Другой профиль':'Подключить браузер'
  if($('wp-block').hidden)$('wpExport').textContent=$('wpExport').dataset.label
 }
 function render(r){
  const before=snapshot
  if(before&&waiting==null&&!r.Running&&!$('wp-report').hidden){
   const lastOpen=$('wpList').querySelector('details[open]')?.parentElement.dataset.key
   const prior=lastOpen&&(before.Items||[]).find(i=>JSON.stringify([i.Browser,i.Profile,i.ID,i.Version])===lastOpen)
   if(prior&&!inactive(prior)&&(r.Items||[]).some(i=>matches(i,prior)&&i.State==='disabled')){
    watched=prior;waiting=before.Revision
   }
  }
  snapshot=r
  connections(r)
  result(r)
  const items=r.Items||[]
  const issues=items.filter(i=>i.Level===2||i.Level&&!inactive(i))
  $('wpSolutions').textContent='Решения'+(issues.length?' · '+issues.length:'')
  $('wpCountInfo').textContent='Рекомендации по правам не означают заражение. Отключённые и прежние версии с замечаниями · '+r.Inactive+'.'
  const list=$('wpList')
  const open=new Set(Array.from(list.querySelectorAll('details[open]')).map(d=>d.parentElement.dataset.key))
  const offset=list.scrollTop
  const visible=$('wpAll').checked?items:issues
  list.replaceChildren()
  for(const i of visible){
   const n=row(i)
   n.dataset.key=JSON.stringify([i.Browser,i.Profile,i.ID,i.Version])
   if(open.has(n.dataset.key)&&n.querySelector('details'))n.querySelector('details').open=true
   list.append(n)
  }
  if(!visible.length)list.textContent=!r.At?'Проверяю…':r.Skipped||r.StatusGaps?'Есть пропуски. Повтори проверку.':!r.Checked?'Доступных версий расширений пока нет.':'По проверенным версиям нет активных замечаний.'
  list.scrollTop=offset
 }
 $('wpAll').onchange=()=>{if(snapshot)render(snapshot)}
 $('wpRecheck').onclick=()=>verify()
 $('wpRepair').onclick=async()=>{
  $('wpRepair').disabled=true
  try{
   const r=await refresh('repair')
   if(r){
    $('wpRepairBox').open=false
    repairPending=true;waiting=snapshot.Revision
    feedback('Восстановление выполнено. Проверяю файлы…')
    if(!r.Running){waiting=-1;result(r)}
   }
  }finally{$('wpRepair').disabled=false}
 }
 return render
}
