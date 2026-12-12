'use strict';
const app = document.querySelector('#app');
const nav = document.querySelector('#nav');
import {api, APIError} from './api.js';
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
  return new Date(Date.UTC(d.getUTCFullYear(),d.getUTCMonth(),d.getUTCDate()+offset)).toISOString().slice(0,10);
}
const fmt = s => new Date(s+'T12:00:00').toLocaleDateString('ru-RU',{day:'numeric', month:'short',year:'numeric'}).replace(' г.','');
const money = x => x.toLocaleString('ru-RU')+' ₽';
const people = n => n+(n===1?' гость':' гостя');
const nights = n => n+((n%100>=11 && n%100<=14)?' ночей':n%10===1?' ночь':[2,3,4].includes(n%10)?' ночи':' ночей');

const stay = {start_date:date(1), end_date:date(3), guests:2};
const progress = document.querySelector('#progress');
const hero = `<div class="brand"><span>✦</span> Лучшая</div>
  <div class="hero"><img src="lake.svg" alt="Гостиница у озера на закате"></div>`;
const dates = b => fmt(b.start_date) + ' – ' + fmt(b.end_date);
const primary = (act, text, i='next') =>
  `<button class="primary" data-act="${act}">${text}${icon(i)}</button>`;
const link = (act, text) => `<button class="link" data-act="${act}">${text}</button>`;
const alertBox = '<div role="alert"></div>';
const escape = text => String(text).replaceAll('&', '&amp;').replaceAll('<', '&lt;')
  .replaceAll('>', '&gt;').replaceAll('"', '&quot;');

let screen, user, result, category, selected, intentKey, bookings, chosen;
let busy = false;

function error(message) {
  const box = app.querySelector('[role=alert]');
  box.textContent = message;
  box.scrollIntoView({block:'nearest'});
}

// Serialize UI actions so a late response cannot replace a newer screen.
async function run(action) {
  if (busy) return;
  busy = true;
  app.inert = nav.inert = true;
  progress.textContent = 'Загрузка…';
  try {
    await action();
  } catch (e) {
    if ((e.status === 401 || e.code === 'csrf_failed') && user) {
      // Resume only for the same account. Mutations need fresh confirmation.
      const resume = {id:user.id, screen};
      auth('login', resume);
      error('Сессия истекла. Войдите снова, чтобы продолжить.');
    } else {
      error(e instanceof APIError ? e.message : 'Нет ответа от сервера. Проверьте соединение и повторите.');
    }
  } finally {
    progress.textContent = '';
    app.inert = nav.inert = busy = false;
  }
}

function view(name, html, title='') {
  screen = name;
  app.innerHTML = (title ? `<header><button aria-label="Назад" data-act="back">${icon('back')}</button>
    <h1>${title}</h1></header>` : '') + html;
  nav.hidden = !user;
  const mine = ['mine','cancel','done'].includes(name);
  nav.innerHTML = user ? ['Поиск','Мои брони'].map((text,i) => `<button data-act="${i?'mine':'home'}"
    aria-current="${mine===!!i}">${icon(i?'book':'search')}${text}</button>`).join('') : '';
  scrollTo(0,0);
}

function auth(mode='login', resume) {
  user = null;
  bookings = chosen = null;
  const login = mode === 'login';
  view('auth', `${hero}
    <h1>${login?'Вход':'Регистрация'}</h1>
    <form>
      <section class="card fields">
        <label>Email<input id="email" type="email" required maxlength="254"
          placeholder="guest@example.test" autocomplete="username"></label>
        <label>Пароль<input id="password" type="password" required minlength="${login?1:12}"
          placeholder="${login?'Введите пароль':'От 12 до 128 символов'}"
          autocomplete="${login?'current-password':'new-password'}"></label>
      </section>
      ${alertBox}${primary('submit', login?'Войти':'Создать аккаунт')}
    </form>
    ${login?link('register','Зарегистрироваться'):link('login','Уже есть аккаунт? Войти')}
    <p class="note">Учебный проект. Используйте вымышленные данные.</p>`);
  app.querySelector('form').onsubmit = event => {
    event.preventDefault();
    const email = document.querySelector('#email').value.trim();
    const password = document.querySelector('#password').value;
    run(async () => {
      user = (await api[mode]({email, password})).user;
      if (resume?.id === user.id) {
        if (resume.screen === 'confirm') return confirmRoom();
        if (resume.screen === 'cancel' || resume.screen === 'mine') {
          home();
          return mine();
        }
      }
      home();
    });
  };
}

function home() {
  result = selected = intentKey = chosen = bookings = null;
  category = '';
  view('home', `${hero}
    <h1>Найти номер</h1>
    <section class="search">
      <div class="dates">${[['start_date','Заезд'],['end_date','Выезд']].map(([id,label])=>`
        <label><span>${icon('date')}${label}</span>
        <b class="calendar" aria-hidden="true">${stay[id]?fmt(stay[id]):'Выбрать'}</b>
        <input aria-label="${label}" type="date" id="${id}" value="${stay[id]}" min="${date()}"></label>`).join('')}</div>
      <div class="row"><span>${icon('user')}Гости</span>
      <div class="counter"><button data-act="minus" aria-label="Убрать гостя">−</button>
      <b id="count"></b><button data-act="plus" aria-label="Добавить гостя">+</button></div></div>
    </section>
    ${alertBox}${primary('search','Показать номера')}
    <div class="account"><small>${escape(user.email)}</small>${link('logout','Выйти')}</div>`);
  counter();
}

function counter() {
  document.querySelector('#count').textContent = stay.guests;
  app.querySelector('[data-act=minus]').disabled = stay.guests <= 1;
  app.querySelector('[data-act=plus]').disabled = stay.guests >= 4;
}

async function search() {
  for (const id of ['start_date','end_date']) stay[id] = document.getElementById(id).value;
  if (!stay.start_date || !stay.end_date) return error('Выберите даты заезда и выезда.');
  if (stay.end_date <= stay.start_date) return error('Выезд должен быть позже заезда.');
  result = await api.rooms(stay);
  results();
}

function results() {
  const types = [...new Set(result.rooms.map(r => r.type))];
  const rooms = result.rooms.filter(r => !category || r.type === category);
  view('results', `
    <button class="summary" data-act="home">${dates(stay)} · ${people(stay.guests)} <u>Изменить</u></button>
    ${alertBox}
    ${rooms.length ? `<label class="row"><span>${icon('bed')}Категория</span>
      <select aria-label="Категория" id="type"><option value="">Все номера</option>
      ${types.map(t => `<option>${escape(t)}</option>`).join('')}</select></label>`
      : empty('Свободных номеров нет','Попробуйте другие даты или число гостей.','home','Изменить поиск')}
    ${rooms.map(r => `<button class="room card" data-act="choose" data-no="${r.room_number}">
      <img alt="" class="photo p${r.room_number}" src="room.svg"><div><h2>${escape(r.type)}</h2>
      <p>№ ${r.room_number} · Мест: ${r.capacity}</p>
      <strong>${money(r.price*result.nights)}</strong> <small>за ${nights(result.nights)}</small>
      </div>${icon('next')}</button>`).join('')}`, 'Номера');
  if (rooms.length) document.querySelector('#type').value = category;
}

function empty(title,body,act,text) {
  return `<div class="empty">${icon('book')}<h2>${title}</h2><p>${body}</p>${primary(act,text)}</div>`;
}

function ticket(b) {
  return `<section class="card ticket"><h2>Номер № ${b.room_id}</h2>
    <p>${dates(b)}</p><b>${b.status === 'cancelled'?'Отменена':'Активна'}</b>
    <div class="row">${people(b.guests)}<strong>${money(b.total)}</strong></div></section>`;
}

function confirmRoom() {
  view('confirm', `<img class="cover p${selected.room_number}" src="room.svg" alt="Иллюстрация номера">
    <h2>${escape(selected.type)} · № ${selected.room_number}</h2>
    <section class="card info">
    <div class="row">Заезд<b>${fmt(stay.start_date)}</b></div>
    <div class="row">Выезд<b>${fmt(stay.end_date)}</b></div>
    <div class="row">Гости<b>${stay.guests}</b></div>
    <div class="row">${money(selected.price)} × ${nights(result.nights)}
      <strong>${money(selected.price*result.nights)}</strong></div></section>
    ${alertBox}${primary('book','Забронировать','tick')}
    <p class="note">Без оплаты. Отмена доступна до дня заезда по UTC.</p>`, 'Проверка брони');
}

async function book() {
  try {
    const b = await api.book({...stay, room_id:selected.room_number}, intentKey);
    view('done', `<div class="empty"><div class="seal">${icon('tick')}</div>
      <h1>Номер забронирован</h1></div>${ticket(b)}${alertBox}${primary('mine','Мои брони')}`);
  } catch (e) {
    if (e.code !== 'room_unavailable') throw e;
    home();
    error('Этот номер уже занят. Обновите поиск, чтобы выбрать другой.');
  }
}

async function mine() {
  bookings = (await api.bookings()).bookings;
  view('mine', '<h1>Мои брони</h1>' + alertBox + (bookings.length ? bookings.map((b,i) => `
    <article>${ticket(b)}${b.status === 'active' && b.start_date > date()
      ? `<button class="link" data-act="ask" data-index="${i}">Отменить бронь</button>` : ''}</article>`).join('')
    : empty('Здесь пока пусто','Выберите даты и найдите подходящий номер.','home','Найти номер')));
}

function back() {
  if (screen === 'confirm') results();
  else if (['done','cancel'].includes(screen)) return mine();
  else home();
}

window.goBack = () => {
  if (busy) return true;
  if (!user || screen === 'home') return false;
  run(back);
  return true;
};

document.addEventListener('input', e => {
  const {id,value} = e.target;
  if (id === 'type') {
    category = value;
    results();
  }
  if (['start_date','end_date'].includes(id)) {
    stay[id] = value;
    e.target.previousElementSibling.textContent = value ? fmt(value) : 'Выбрать';
  }
  const box = app.querySelector('[role=alert]');
  if (box) box.textContent = '';
});

const actions = {
  register: () => auth('register'),
  login: () => auth(),
  logout: async () => { await api.logout(); auth(); },
  plus: () => { stay.guests++; counter(); },
  minus: () => { stay.guests--; counter(); },
  home, back, mine, search, book,
  choose: ({no}) => {
    selected = result.rooms.find(r => r.room_number === Number(no));
    intentKey = crypto.getRandomValues(new Uint32Array(4)).join('-');
    confirmRoom();
  },
  ask: ({index}) => {
    chosen = bookings[index];
    view('cancel', ticket(chosen) + alertBox + primary('cancel','Отменить бронь','tick')
      + link('mine','Оставить бронь'), 'Отменить бронь?');
  },
  cancel: async () => {
    const b = await api.cancel(chosen.id);
    view('done', '<h1>Бронь отменена</h1>' + ticket(b) + alertBox + primary('mine','Мои брони'));
  },
  retry: start
};

document.addEventListener('click', e => {
  if (e.target.type === 'date' && e.target.showPicker) {
    try { e.target.showPicker(); } catch { /* The system picker may already be open. */ }
  }
  const button = e.target.closest('button');
  if (!button || button.disabled || button.dataset.act === 'submit') return;
  run(() => actions[button.dataset.act](button.dataset));
});

async function start() {
  try {
    const session = await api.me();
    if (!session.csrf_token) return auth();
    user = session.user;
    home();
  } catch (e) {
    if (e.status === 401) return auth();
    view('offline', hero + '<h1>Не удалось открыть гостиницу</h1>' + alertBox + primary('retry','Повторить'));
    throw e;
  }
}

run(start);
