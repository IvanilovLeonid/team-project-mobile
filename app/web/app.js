'use strict';
const app = document.querySelector('#app');
const nav = document.querySelector('#nav');
const key = 'hotel.v1';
const icons = {
  search:'<circle cx="10" cy="10" r="7"/><path d="m15 15 6 6"/>',
  book:'<path d="M5 3h14v18l-7-5-7 5z"/>',
  back:'<path d="M20 12H4m7-7-7 7 7 7"/>',
  next:'<path d="M4 12h16m-7-7 7 7-7 7"/>',
  date:'<rect x="3" y="5" width="18" height="16" rx="3"/><path d="M8 3v4m8-4v4M3 11h18"/>',
  user:'<circle cx="12" cy="7" r="4"/><path d="M4 21v-2a8 7 0 0 1 16 0v2"/>',
  tick:'<path d="m4 12 5 5L20 6"/>',
  bed:'<path d="M3 20V7a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v13M3 17h18M3 12h18M12 5v7"/>'
};
const icon = name => '<svg aria-hidden="true" viewBox="0 0 24 24">'+icons[name]+'</svg>';
function date(offset=0) {
  const d = new Date();
  return new Date(Date.UTC(d.getFullYear(),d.getMonth(),d.getDate()+offset)).toISOString().slice(0,10);
}
const fmt = s => new Date(s+'T12:00:00').toLocaleDateString('ru-RU',{day:'numeric', month:'short',year:'numeric'}).replace(' г.','');
const money = x => x.toLocaleString('ru-RU')+' ₽';
const people = n => n+(n===1?' гость':' гостя');
const nights = n => n+((n%100>=11 && n%100<=14)?' ночей':n%10===1?' ночь':[2,3,4].includes(n%10)?' ночи':' ночей');
const query = {start_date:date(1),end_date:date(3),guests:2,room_id:0};
let type='', catalogue=[], screen='home', result, chosen, historyList=[];
const detail = {
 101:'Односпальная кровать · 14 м²',203:'Большая кровать · 22 м²',305:'Рабочая зона · 25 м²',
 302:'Гостиная зона · 32 м²',204:'Две спальни · 40 м²',401:'Вид на озеро · 46 м²',402:'Кухня и терраса · 60 м²'
};
const roomFor = b => catalogue.find(r=>r.room_number===b.room_id);
function request(action, selection=query) {
  return JSON.parse(hotelEngine(JSON.stringify({action,selection,type,history:historyList,today:date()})));
}
function persist(r) {
  if (r.error) return error(r.error);
  try { localStorage.setItem(key,JSON.stringify(r.history)); }
  catch { return error('Не удалось сохранить изменения. Проверьте свободное место.'); }
  historyList=r.history;
  return true;
}
function error(msg) {
  const a=app.querySelector('[role=alert]');
  a.textContent=msg;
  a.scrollIntoView({block:'nearest'});
  return false;
}
const alertBox='<div role="alert"></div>';
const primary = (id,text,i='next')=>'<button class="primary" data-act="'+id+'">'+text+icon(i)+'</button>';
function view(name,html,title='') {
  screen=name;
  app.innerHTML=(title?'<header><button aria-label="Назад" data-act="back">'+icon('back')+'</button><h1>'+title+'</h1></header>':'')+html;
  const mine=['mine','cancel','done'].includes(name);
  nav.innerHTML=['Поиск','Мои брони'].map((text,i)=>'<button data-act="'+(i?'mine':'home')+'" aria-current="'+(mine===!!i)+'">'+icon(i?'book':'search')+text+'</button>').join('');
  scrollTo(0,0);
}
function home(){
  view('home',`
    <div class="brand"><span>✦</span> Лучшая <small>Демо</small></div>
    <div class="hero"><img src="lake.svg" alt="Гостиница у озера на закате"></div>
    <h1>Найти номер</h1>
    <section class="search">
      <div class="dates">${[['start_date','Заезд'],['end_date','Выезд']].map(([id,label])=>`
        <label><span>${icon('date')}${label}</span>
        <b class="calendar" aria-hidden="true">${query[id]?fmt(query[id]):'Выбрать'}</b>
        <input aria-label="${label}" type="date" id="${id}" value="${query[id]}" min="${date()}"></label>`).join('')}</div>
      <div class="row"><span>${icon('user')}Гости</span>
      <div class="counter"><button data-act="minus" aria-label="Убрать гостя">−</button><b id="count"></b><button data-act="plus" aria-label="Добавить гостя">+</button></div></div>
      <label class="row"><span>${icon('bed')}Категория</span>
      <select aria-label="Категория" id="type"><option value="">Все номера</option>${catalogue.map(r=>'<option>'+r.type+'</option>').join('')}</select></label>
    </section>
    ${alertBox}${primary('search','Показать номера')}
    <p class="note">Учебные брони хранятся на этом устройстве</p>`);
  document.querySelector('#type').value=type;
  counter();
}
function counter(){
  document.querySelector('#count').textContent=query.guests;
  app.querySelector('[data-act=minus]').disabled=query.guests<=1;
  app.querySelector('[data-act=plus]').disabled=query.guests>=4;
}
const dates = b=>fmt(b.start_date)+' – '+fmt(b.end_date);
function search(){
  result=request('search');
  if(result.error){home();return error(result.error);}
  view('results',`
   <button class="summary" data-act="home">${dates(query)} · ${people(query.guests)} <u>Изменить</u></button>
   ${result.rooms.length?'<p class="label">Доступно · '+result.rooms.length+'</p>':empty('Свободных номеров нет','Попробуйте другие даты или категорию.','home','Изменить поиск')}
   ${result.rooms.map(r=>`<button class="room card" data-act="choose" data-no="${r.room_number}">
    <img alt="" class="photo p${r.room_number}" src="room.svg"><div><h2>${r.type}</h2><p>№ ${r.room_number} · ${detail[r.room_number]}</p>
    <strong>${money(r.price*result.nights)}</strong> <small>за ${nights(result.nights)}</small></div>${icon('next')}</button>`).join('')}`,'Номера');
}
function empty(title,body,act,text){
 return `<div class="empty">${icon('book')}<h2>${title}</h2><p>${body}</p>${primary(act,text)}</div>`;
}
function ticket(b){
 const r=roomFor(b);
 return `<section class="card ticket"><h2>${r.type} · № ${b.room_id}</h2><p>${dates(b)}</p>
 <div class="row">${people(b.guests)}<strong>${money(b.total)}</strong></div></section>`;
}
function confirmRoom(){
 const r=roomFor(query);
 view('confirm',`<img class="cover p${r.room_number}" src="room.svg" alt="Иллюстрация номера">
 <h1>${r.type} · № ${r.room_number}</h1><p>${detail[r.room_number]}</p>
 <section class="card info">
 <div class="row">Заезд<b>${fmt(query.start_date)}</b></div>
 <div class="row">Выезд<b>${fmt(query.end_date)}</b></div>
 <div class="row">Гости<b>${query.guests}</b></div>
 <div class="row">${money(r.price)} × ${nights(result.nights)}<strong>${money(r.price*result.nights)}</strong></div></section>
 ${alertBox}${primary('book','Забронировать','tick')}
 <p class="note">Демо · Без оплаты и передачи данных</p>`,'Проверка брони');
}
function mine(){
 view('mine','<h1>Мои брони</h1>'+ (historyList.length?historyList.map(b=>`
  <article>${ticket(b)}${b.start_date>=date()?'<button class="link" data-act="ask" data-no="'+b.id+'">Отменить бронь</button>':''}</article>`).join(''):empty('Здесь пока пусто','Выберите даты и найдите подходящий номер.','home','Найти номер')),'');
}
window.goBack=function(){
 if(screen==='home')return false;
 if(screen==='confirm')search();
 else if(['done','cancel'].includes(screen))mine();
 else home();
 return true;
};
document.addEventListener('input',e=>{
 const id=e.target.id;
 if(id==='type')type=e.target.value;
 if(['start_date','end_date'].includes(id)){
    query[id]=e.target.value;
    e.target.previousElementSibling.textContent=query[id]?fmt(query[id]):'Выбрать';
  }
 const box=app.querySelector('[role=alert]');
 if(box)box.textContent='';
});
document.addEventListener('click',e=>{
 if(e.target.type==='date' && e.target.showPicker){
   try { e.target.showPicker(); } catch { /* The system picker may already be open. */ }
 }
 const button=e.target.closest('button');
 if(!button || button.disabled)return;
 const no=Number(button.dataset.no);
 switch(button.dataset.act){
 case 'plus':query.guests++;counter();break;
 case 'minus':query.guests--;counter();break;
 case 'home':home();break;
 case 'back':window.goBack();break;
 case 'mine':mine();break;
 case 'search':
   for(const id of ['start_date','end_date'])query[id]=document.getElementById(id).value;
   type=document.querySelector('#type').value;
   search();break;
 case 'choose':query.room_id=no;confirmRoom();break;
 case 'book':
   if(screen!=='confirm'||!persist(request('book')))break;
   view('done',`<div class="empty"><div class="seal">${icon('tick')}</div><h1>Номер забронирован</h1>
    <p>Учебная бронь сохранена на устройстве</p></div>${ticket(historyList[0])}${primary('mine','Мои брони')}`);break;
 case 'ask':
   chosen=historyList.find(b=>b.id===no);
   view('cancel',ticket(chosen)+alertBox+primary('cancel','Отменить бронь','tick')+'<button class="link" data-act="mine">Оставить бронь</button>','Отменить бронь?');break;
 case 'cancel':if(persist(request('cancel',chosen)))mine();break;
 }
});
async function start(){
 const runtime=new Go();
 const bytes=await (await fetch('engine.wasm')).arrayBuffer();
 const module=await WebAssembly.instantiate(bytes,runtime.importObject);
 runtime.run(module.instance);
 catalogue=request('catalogue').rooms;
 historyList=JSON.parse(localStorage.getItem(key)||'[]');
 if(!Array.isArray(historyList)||!historyList.every(b=>roomFor(b)&&Number.isInteger(b.id)&&Number.isInteger(b.total)&&Number.isInteger(b.guests)))throw Error();
 home();
}
start().catch(()=>{app.textContent='Не удалось загрузить приложение. Обновите Android System WebView и перезапустите приложение. Если данные повреждены, очистите хранилище приложения. Это удалит учебные брони.';});
