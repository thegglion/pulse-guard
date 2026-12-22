'use strict'

// Reuse the dashboard snapshot. Updates to readouts must never replace active inputs.
let monitoringRevision=0
function diskThresholds(m){
 return [...(m.Data.Disks||[]).map(d=>['Disk'+d.Drive[0],'Диск '+d.Drive,.1,5000,.1,m.Settings.Limits?.[d.Drive]??d.Limit]),['RAM','Оперативная память',.25,1024,.25,m.Settings.RAM]]
}

function remainingTime(seconds){
 if(seconds<60)return 'меньше минуты'
 if(seconds<3600)return 'около '+Math.floor(seconds/60)+' мин'
 if(seconds<86400)return 'около '+formats[1].format(seconds/3600)+' ч'
 return 'около '+formats[1].format(seconds/86400)+' дн.'
}

function driveForecast(m){
 const lines=(m.Data.Disks||[]).filter(d=>d.Total).map(d=>{
  const limit=formats[1].format(d.Limit)+' ГиБ'
  if(d.Free<=d.Limit*1024**3)return d.Drive+' порог '+limit+' достигнут'
  if(!d.Rate)return ''
  return d.Drive+' место убывает на '+size(d.Rate,1)+'/с'+(d.Seconds?' · до порога '+limit+' '+remainingTime(d.Seconds):'')
 }).filter(Boolean)
 return lines.join(' / ')||'Прогноз появится при устойчивом уменьшении свободного места'
}

function headroomCards(m){
 const d=m.Data||{}
 const rows=[...(d.Disks||[]).map(v=>['Диск '+v.Drive,v.Free,v.Total,v.Limit]),['RAM',d.RAMFree,d.RAMTotal,m.Settings.RAM]]
 return rows.map(([name,free,total,min])=>{
  const share=total?Math.min(100,Math.max(0,100*free/total)):0
  return `<div class="reserve${total&&free<=min*1024**3?' low':''}">
   <div>${name}</div>
   <b>${total?size(free):'—'}</b><small>${total?'из '+size(total):'нет данных'}</small>
   <span aria-hidden="true"><i style="width:${share}%"></i></span>
  </div>`
 }).join('')
}

function updateMonitoring(m){
 const widget=$('#widget'),d=m?.Data
 widget.disabled=!m?.Settings||!!m.StartPending
 widget.classList.toggle('visibleWidget',!!d?.Visible)
 widget.title='Виджет и оповещения'+(m?.Settings?(d?.Visible?' · на рабочем столе':' · скрыт'):'')
 const banner=$('#headroomAlert')
 const message=d?.Severity>0?(d.Message||'Проверьте запас памяти и свободное место на дисках'):''
 banner.hidden=!message
 banner.classList.toggle('critical',d?.Severity>=2)
 if(banner.firstElementChild.textContent!==message)banner.firstElementChild.textContent=message

 const form=$('#monitorSettings')
 if(!form||!m?.Settings)return
 const share=m.Share||{}
 $('#reserveStats').innerHTML=headroomCards(m)
 $('#reserveTime').textContent=stamp(d?.At)
 $('#reserveTrend').textContent=driveForecast(m)
 $('#reserveWarning').hidden=!message
 $('#reserveWarning').textContent=message
 $('#sharedInfo').hidden=!share.Path
 $('#shareFolder').textContent=share.Path?('Общая папка · '+share.Path+' · '+(share.Watching?'подключена':'нет наблюдения')+' · меток '+num(share.Imported)):''
 paintPreview(m.Data)
 $('#autoCount').textContent='Автоматических меток · '+num(m.AutoCount)
 const errors=[m.ProfileIssue,m.StartError,m.AutoError,share.Error].filter(Boolean)
 $('#monitoringIssues').hidden=!errors.length
 $('#monitoringIssues').textContent=errors.join(' · ')
 // Hiding the native widget also updates its saved visibility.
 const visible=form.elements.Visible
 if(visible.checked===visible.defaultChecked)visible.checked=m.Settings.Visible
 visible.defaultChecked=m.Settings.Visible
 const launch=form.elements.StartOnLogin
 if(launch.checked===launch.defaultChecked)launch.checked=m.StartOnLogin
 launch.defaultChecked=m.StartOnLogin
}

function monitoringSwitch(name,title,checked){
 return `<label class="prefSwitch"><input type="checkbox" role="switch" name="${name}" ${checked?'checked':''}><span>${title}</span></label>`
}

function showMonitoring(){
 const m=L?.Monitoring
 if(m?.StartPending){$('#body').innerHTML='<div class="blank">Windows проверяет автозапуск…</div>';return}
 if(!m?.Settings)return toast('Дождитесь загрузки показателей')
 const s=m.Settings
 $('#body').innerHTML=PulseSettings.html()+`<section class="panel pgMonitor"><h2>Виджет и мониторинг</h2><form id="monitorSettings" autocomplete="off">
 <details><summary>Свободное место и прогноз</summary><section class="reserveBox">
  <div class="between"><strong>Свободно сейчас</strong><small id="reserveTime"></small></div>
  <div id="reserveStats"></div>
  <div class="row"><i>${icon('growth')}</i><span id="reserveTrend"></span></div>
  <div id="reserveWarning" class="note" role="status" hidden></div>
 </section></details>
 <div class="displayPrefs">
  ${monitoringSwitch('Visible','Виджет на рабочем столе',s.Visible)}
  ${monitoringSwitch('StartOnLogin','Запускать Pulse при входе в Windows',m.StartOnLogin)}
 </div>
 ${styleEditor(m)}<details><summary>Пороги, метки и лицензии</summary><section class="alertPrefs">
  ${monitoringSwitch('Alerts','Предупреждения о дисках и RAM',s.Alerts)}
  <small>Предупреждать, когда свободный объём опустится до порога. Прогноз для каждого диска учитывает до пяти последних минут.</small>
  <div class="limitControls">${diskThresholds(m).map(([name,label,min,max,step,value])=>`<label>${label}
   <span><input type="number" name="${name}" aria-label="${label}, порог в ГиБ" inputmode="decimal" min="${min}" max="${max}" step="${step}" value="${attr(value)}" required><i>ГиБ</i></span>
  </label>`).join('')}</div>
 </section>
 <section class="sharedPrefs">
  <div class="between wrap">
   ${monitoringSwitch('Auto','Помечать данные без метки Codex',s.Auto)}
   <small id="autoCount"></small>
  </div>
  <small>Pulse помечает новые данные в отслеживаемых папках для проверки. Удаление требует вашего подтверждения.</small>
  <details id="sharedInfo" hidden><summary>Локальное подключение</summary><p id="shareFolder"></p></details>
 </section>
 <details id="notices"><summary>Лицензии компонентов</summary><pre style="white-space:pre-wrap;overflow-wrap:anywhere;max-height:12rem;overflow:auto"></pre></details>
 </details><div id="monitoringIssues" role="status" class="note" hidden></div>
 <div class="monitorFooter">
  <div id="monitoringError" class="note" role="alert" hidden></div>
  <div class="between wrap">
   <button type="button" class="link" data-act="allMarks">${icon('tag')}Все метки</button>
   <div class="row"><button type="button" class="btn" id="pgReset">Сбросить изменения</button>
   <button type="submit" class="btn main">Сохранить настройки мониторинга</button></div>
  </div>
 </div>
 </form></section>`
 PulseSettings.bind()
 const form=$('#monitorSettings')
 $('#pgReset').onclick=showMonitoring
 form.addEventListener('submit',saveMonitoring)
 form.oninput=()=>paintPreview(L.Monitoring.Data)
 form.querySelector('#notices').ontoggle=async e=>{
  const box=e.currentTarget
  if(box.open)box.querySelector('pre').textContent=await api('licenses').catch(()=>'Не удалось прочитать лицензии')
 }
 form.querySelector('#meterOrder').onclick=e=>{
 const b=e.target.closest('button');if(!b)return
 const row=b.parentNode,prev=row.previousElementSibling,next=row.nextElementSibling
 if(b.value==='up'&&prev)prev.before(row)
 if(b.value==='down'&&next)next.after(row)
 paintPreview(L.Monitoring.Data)
 }
 updateMonitoring(m)
}

async function saveMonitoring(e){
 e.preventDefault()
 const form=e.currentTarget,fields=form.elements
 const save=form.querySelector('button[type="submit"]')
 if(save.disabled||!form.reportValidity())return
 const data={Style:widgetStyle(form)}
 if(data.Style.Hidden.length===data.Style.Order.length)return toast('Выбери хотя бы один показатель')
 for(const key of ['Visible','Alerts','Auto','StartOnLogin'])data[key]=fields[key].checked
 data.RAM=fields.RAM.valueAsNumber
 data.Limits={...L.Monitoring.Settings.Limits}
 for(const input of form.querySelectorAll('input[name^="Disk"]'))data.Limits[input.name.slice(4)+':']=input.valueAsNumber
 const error=$('#monitoringError')
 error.hidden=true
 save.disabled=true
 try{
  const fresh=await api('monitoring',data)
  if(!fresh?.Settings)throw Error('Не удалось проверить сохранение настроек')
  monitoringRevision++
  L.Monitoring=fresh
  updateMonitoring(fresh)
  if(form.isConnected){
   if(fresh.StartOnLogin!==data.StartOnLogin)throw Error(fresh.StartError||'Не удалось изменить автозапуск Pulse')
   toast('Настройки мониторинга сохранены')
  }
 }catch(err){
  if(form.isConnected){error.textContent=err.message;error.hidden=false}
  else toast(err.message)
 }finally{save.disabled=false}
}


function widgetStyle(form){
 const f=form.elements,boxes=[...form.querySelectorAll('#meterOrder input')]
 return {Scale:+f.Scale.value,Opacity:+f.Opacity.value,Theme:f.Theme.value,Horizontal:f.Horizontal.checked,Locked:f.Locked.checked,NoBars:f.NoBars.checked,
 Order:boxes.map(x=>x.value),Hidden:boxes.filter(x=>!x.checked).map(x=>x.value)}
}
function styleEditor(m){
 const s=m.Settings.Style||{},keys=[...(m.Data.Disks||[]).map(d=>d.Drive),'RAM','CPU','GPU']
 const order=[...new Set([...(s.Order||[]),...keys])].filter(k=>keys.includes(k))
 return `<div class="widgetEdit">
 <div><div class="mPreview" id="meterPreview"></div><small>Заполненность дисков и RAM, загрузка CPU и самого занятого движка GPU. Прочерк означает, что замера нет.</small></div>
 <div><div id="meterOrder">${order.map(k=>`<div><label><input type="checkbox" value="${attr(k)}" ${s.Hidden?.includes(k)?'':'checked'}>${esc(k)}</label><button type="button" value="up" aria-label="${attr(k)} выше">↑</button><button type="button" value="down" aria-label="${attr(k)} ниже">↓</button></div>`).join('')}</div>
 <label>Масштаб <output id="zoomVal"></output><input name="Scale" type="range" min="75" max="175" step="5" value="${s.Scale||100}"></label>
 <label>Непрозрачность <output id="opacityVal"></output><input name="Opacity" type="range" min="40" max="100" step="5" value="${s.Opacity||100}"></label>
 <label>Палитра <select name="Theme">${[['','Цветная'],['mint','Мята'],['mono','Графит']].map(([k,v])=>`<option value="${k}" ${k===s.Theme?'selected':''}>${v}</option>`).join('')}</select></label></div></div>
 <div class="displayPrefs">${monitoringSwitch('Horizontal','В строку',s.Horizontal)}${monitoringSwitch('NoBars','Только числа',s.NoBars)}${monitoringSwitch('Locked','Закрепить позицию',s.Locked)}</div>
 <small>Перетащи виджет мышью. Клик открывает Pulse, правая кнопка переключает «Поверх окон», средняя скрывает виджет.</small>`
}
function paintPreview(d){
 const f=$('#monitorSettings'),box=$('#meterPreview')
 if(!box)return
 const s=widgetStyle(f)
 $('#zoomVal').textContent=s.Scale+'%'
 $('#opacityVal').textContent=s.Opacity+'%'
 const used=(a,b)=>b?100*(1-a/b):null
 const vals={RAM:[used(d.RAMFree,d.RAMTotal),'#c0adff'],CPU:[d.CPUReady?d.CPU:null,'#ffcb82'],GPU:[d.GPUReady?d.GPU:null,'#ff92bd']}
 ;(d.Disks||[]).forEach((v,i)=>vals[v.Drive]=[used(v.Free,v.Total),['#75ffe1','#79cfff','#bdaaff'][i%3]])
 box.style.opacity=s.Opacity/100;box.style.zoom=s.Scale/100
 box.className='mPreview'+(s.Horizontal?' wide':'')
 box.innerHTML=s.Order.filter(k=>!s.Hidden.includes(k)).map(k=>{
 const [v,color]=vals[k]||[null,'#aaa']
 return `<div style="color:${s.Theme==='mint'?'#75ffe1':s.Theme?'#d4ddf7':color}">${esc(k)}${s.NoBars?'':`<span><i style="width:${v||0}%"></i></span>`}<b>${v==null?'—':Math.round(v)+'%'}</b></div>`
 }).join('')
}
