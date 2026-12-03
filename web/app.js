'use strict';
// Клиентская часть: одностраничное приложение на чистом JavaScript, маршруты через hash (#/...).

const app = document.getElementById('app');
const nav = document.getElementById('nav');
let me = null; // текущий пользователь (null, если не вошёл)

// Статусы зубов: подпись и цвет на схеме.
const TOOTH = {
  healthy: ['Здоров', '#ffffff'],
  caries: ['Кариес', '#e66767'],
  filling: ['Пломба', '#6aa7e8'],
  crown: ['Коронка', '#f2c14e'],
  removed: ['Удалён', '#d0d0d0'],
};
const APPT = { scheduled: 'Запланирован', completed: 'Завершён', cancelled: 'Отменён', no_show: 'Неявка' };

// esc экранирует текст перед вставкой в HTML (защита от XSS).
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
// getCookie читает значение cookie (нужно для csrf-токена).
const getCookie = n => (document.cookie.split('; ').find(c => c.startsWith(n + '=')) || '').split('=')[1] || '';
// fmt форматирует дату и время по-русски.
const fmt = iso => new Date(iso).toLocaleString('ru-RU', { timeZone: 'Europe/Samara', day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' });
// today возвращает сегодняшнюю дату в формате ГГГГ-ММ-ДД.
const today = () => new Date().toLocaleDateString('sv-SE', { timeZone: 'Europe/Samara' });
const $ = s => app.querySelector(s);

// api отправляет запрос к серверу; для изменяющих запросов добавляет CSRF-заголовок.
async function api(path, method = 'GET', body) {
  const opt = { method, headers: {} };
  if (method !== 'GET') {
    opt.headers['Content-Type'] = 'application/json';
    opt.headers['X-CSRF-Token'] = getCookie('csrf');
    if (body !== undefined) opt.body = JSON.stringify(body);
  }
  const r = await fetch('/api' + path, opt);
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(data.error || 'Ошибка ' + r.status);
  return data;
}

// loadMe запрашивает текущего пользователя и обновляет меню.
async function loadMe() {
  try { me = await api('/me'); } catch { me = null; }
  renderNav();
}

// renderNav рисует меню в зависимости от роли пользователя.
function renderNav() {
  const links = ['<a href="#/">Главная</a>', '<a href="#/book">Запись</a>'];
  if (!me) links.push('<a href="#/login">Вход</a>', '<a href="#/register">Регистрация</a>');
  else {
    const page = { patient: ['#/cabinet', 'Мой кабинет'], doctor: ['#/doctor', 'Приёмы'], admin: ['#/admin', 'Админ-панель'] }[me.role];
    links.push(`<a href="${page[0]}">${page[1]}</a>`, `<a href="#/logout">Выйти (${esc(me.full_name)})</a>`);
  }
  nav.innerHTML = links.join('');
}

// ---------- Зубная формула ----------

const POS = ['', 'центральный резец', 'боковой резец', 'клык', 'первый премоляр', 'второй премоляр', 'первый моляр', 'второй моляр', 'третий моляр (зуб мудрости)'];
const QUARTER = ['', 'верхний правый', 'верхний левый', 'нижний левый', 'нижний правый'];
// toothName переводит номер FDI в понятное название, например 26 → «верхний левый первый моляр».
const toothName = n => `${QUARTER[Math.floor(n / 10)]} ${POS[n % 10]}`;
// cap делает первую букву заглавной.
const cap = s => s.charAt(0).toUpperCase() + s.slice(1);

// chart выводит два ряда зубов в обычной HTML-таблице.
function chart(el, states, onClick) {
  const upper = [18, 17, 16, 15, 14, 13, 12, 11, 21, 22, 23, 24, 25, 26, 27, 28];
  const lower = [48, 47, 46, 45, 44, 43, 42, 41, 31, 32, 33, 34, 35, 36, 37, 38];
  const row = numbers => numbers.map(n => {
    const item = states.find(s => s.tooth_number === n);
    const [label, color] = TOOTH[item ? item.status : 'healthy'];
    return `<td><button class="tooth" data-n="${n}" style="background:${color}"
      title="${esc(cap(toothName(n)))} — ${label}">${n}</button></td>`;
  }).join('');
  el.innerHTML = `<div class="legend">${Object.values(TOOTH).map(([t, c]) => `<span><i style="background:${c}"></i>${t}</span>`).join('')}</div>
    <p class="hint">Слева — правая сторона пациента, справа — левая.</p>
    <div class="tooth-scroll"><table class="tooth-table">
    <tr><th colspan="16">Верхняя челюсть</th></tr><tr>${row(upper)}</tr>
    <tr><th colspan="16">Нижняя челюсть</th></tr><tr>${row(lower)}</tr>
    </table></div><p class="hint">Выберите номер зуба (FDI), чтобы посмотреть его состояние.</p>`;
  el.querySelectorAll('.tooth').forEach(b => b.onclick = () => onClick(+b.dataset.n));
}

// toothPanel показывает название и статус зуба, его историю лечения и (для врача) форму смены статуса.
async function toothPanel(el, patientId, n, current, editable, onSaved) {
  const history = await api(`/patients/${patientId}/teeth/${n}/history`);
  el.innerHTML = `<h3>Зуб ${n}: ${esc(cap(toothName(n)))}</h3><p>Состояние: <b>${TOOTH[current || 'healthy'][0]}</b></p>
    ${editable ? `<div class="row"><select id="st">${Object.entries(TOOTH).map(([k, v]) =>
      `<option value="${k}" ${k === (current || 'healthy') ? 'selected' : ''}>${v[0]}</option>`).join('')}</select>
      <button id="saveSt">Сохранить статус</button></div><div class="msg" id="stMsg"></div>` : ''}
    <h4>История лечения</h4>
    ${history.length ? `<table><tr><th>Дата</th><th>Услуга</th><th>Врач</th><th>Цена</th></tr>${history.map(h =>
      `<tr><td>${fmt(h.date)}</td><td>${esc(h.service)}</td><td>${esc(h.doctor)}</td><td>${h.price} ₽</td></tr>`).join('')}</table>`
      : '<p>Записей по этому зубу пока нет.</p>'}`;
  if (editable) {
    el.querySelector('#saveSt').onclick = async () => {
      try { await api(`/patients/${patientId}/teeth/${n}`, 'PUT', { status: el.querySelector('#st').value }); await onSaved(n); }
      catch (e) { el.querySelector('#stMsg').textContent = e.message; }
    };
  }
}

// teethBlock выводит таблицу и панель зуба; editable включает режим врача.
async function teethBlock(box, patientId, editable) {
  box.innerHTML = `<div id="chartBox"></div>
    <div id="toothBox" class="panel">Нажмите на номер зуба в таблице, чтобы увидеть историю лечения.</div>`;
  const draw = async (selected) => {
    const states = await api(`/patients/${patientId}/teeth`);
    const select = async n => {
      const cur = (states.find(s => s.tooth_number === n) || {}).status;
      await toothPanel(box.querySelector('#toothBox'), patientId, n, cur, editable, draw);
    };
    chart(box.querySelector('#chartBox'), states, select);
    if (selected) await select(selected);
  };
  await draw();
}

// ---------- Страницы ----------

// home показывает врачей с рейтингом и кнопкой «Отзывы», а также прайс-лист.
async function home() {
  const [services, doctors] = await Promise.all([api('/services'), api('/doctors')]);
  app.innerHTML = `<h2>Наши врачи</h2><div class="cards">${doctors.map(d => `<div class="card">
      <h3>${esc(d.name)}</h3><p>${esc(d.specialization)}, стаж ${d.experience} лет</p><p>${esc(d.bio)}</p>
      <p>★ ${d.rating || '—'} (отзывов: ${d.reviews})</p>
      <a class="btn" href="#/book?doctor=${d.id}">Записаться</a>
      <button class="secondary" data-reviews="${d.id}">Отзывы</button>
      <div class="reviews" id="rv-${d.id}"></div></div>`).join('')}</div>
    <h2>Прайс-лист</h2><table><tr><th>Услуга</th><th>Время</th><th>Цена</th></tr>${services.map(s =>
      `<tr><td>${esc(s.name)}</td><td>${s.duration_min} мин</td><td>${s.price} ₽</td></tr>`).join('')}</table>`;
  app.querySelectorAll('[data-reviews]').forEach(b => b.onclick = () => toggleReviews(+b.dataset.reviews, true));
}

// toggleReviews раскрывает или скрывает список отзывов о враче; администратор видит кнопку «Скрыть».
async function toggleReviews(doctorId, toggle) {
  const box = $('#rv-' + doctorId);
  if (toggle && box.innerHTML) { box.innerHTML = ''; return; }
  try {
    const list = await api(`/doctors/${doctorId}/reviews`);
    box.innerHTML = list.length ? list.map(r => `<div class="review">
        <b>${esc(r.patient)}</b> ${'★'.repeat(r.rating)}<small> ${fmt(r.created_at)}</small>
        <p>${esc(r.comment) || '<i>без комментария</i>'}</p>
        ${me && me.role === 'admin' ? `<button class="danger" data-hide="${r.id}">Скрыть отзыв</button>` : ''}</div>`).join('')
      : '<p class="hint">Отзывов пока нет.</p>';
    box.querySelectorAll('[data-hide]').forEach(b => b.onclick = async () => {
      try { await api(`/reviews/${b.dataset.hide}/hide`, 'POST'); toggleReviews(doctorId, false); } catch (e) { alert(e.message); }
    });
  } catch (e) { box.innerHTML = `<div class="msg">${esc(e.message)}</div>`; }
}

// book — запись в три шага: специализация, врач, свободный слот.
async function book(params) {
  const [specs, doctors] = await Promise.all([api('/specializations'), api('/doctors')]);
  app.innerHTML = `<h2>Запись на приём</h2><div class="panel form">
    <label>Специализация</label><select id="spec"><option value="">Все</option>${specs.map(s => `<option value="${s.id}">${esc(s.name)}</option>`).join('')}</select>
    <label>Врач</label><select id="doc"></select>
    <p class="hint">Запись на первичную консультацию (30 минут). Время клиники — Самара.</p><label>Дата</label><input type="date" id="date" min="${today()}" value="${today()}">
    <div class="msg" id="msg"></div></div><div class="slots" id="slots"></div>`;
  const spec = $('#spec'), doc = $('#doc'), date = $('#date'), slots = $('#slots'), msg = $('#msg');

  const fillDoctors = () => {
    const list = doctors.filter(d => !spec.value || d.specialization_id == spec.value);
    doc.innerHTML = list.map(d => `<option value="${d.id}">${esc(d.name)} — ${esc(d.specialization)}</option>`).join('');
  };
  const loadSlots = async () => {
    msg.textContent = ''; slots.innerHTML = '';
    if (!doc.value || !date.value) return;
    const list = await api(`/doctors/${doc.value}/slots?date=${date.value}`);
    if (!list.length) { slots.innerHTML = '<p>На эту дату свободного времени нет.</p>'; return; }
    slots.innerHTML = list.map(t => `<button data-t="${t}">${new Date(t).toLocaleTimeString('ru-RU', { timeZone: 'Europe/Samara', hour: '2-digit', minute: '2-digit' })}</button>`).join('');
    slots.querySelectorAll('button').forEach(b => b.onclick = async () => {
      if (!me) { location.hash = '#/login'; return; }
      if (me.role !== 'patient') { msg.textContent = 'Записываться могут только пациенты.'; return; }
      try { await api('/appointments', 'POST', { doctor_id: +doc.value, starts_at: b.dataset.t }); location.hash = '#/cabinet'; }
      catch (e) { msg.textContent = e.message; loadSlots(); }
    });
  };
  spec.onchange = () => { fillDoctors(); loadSlots(); };
  doc.onchange = loadSlots; date.onchange = loadSlots;
  fillDoctors();
  if (params.get('doctor')) doc.value = params.get('doctor');
  loadSlots();
}

// authForm рисует форму входа или регистрации.
function authForm(register) {
  app.innerHTML = `<h2>${register ? 'Регистрация' : 'Вход'}</h2><div class="panel form">
    ${register ? '<label>ФИО</label><input id="fn"><label>Телефон</label><input id="ph"><label>Дата рождения *</label><input id="bd" type="date" required><label>Пол *</label><select id="gender" required><option value="">Выберите пол</option><option value="M">Мужской</option><option value="F">Женский</option></select>' : ''}
    <label>Email</label><input id="em" type="email"><label>Пароль</label><input id="pw" type="password">
    <p><button id="go">${register ? 'Зарегистрироваться' : 'Войти'}</button></p><div class="msg" id="msg"></div></div>`;
  $('#go').onclick = async () => {
    try {
      const body = { email: $('#em').value, password: $('#pw').value };
      if (register) {
        if (!$('#bd').value || !$('#gender').value) throw new Error('Укажите дату рождения и пол');
        body.full_name = $('#fn').value; body.phone = $('#ph').value;
        body.birth_date = $('#bd').value; body.gender = $('#gender').value;
      }
      await api(register ? '/register' : '/login', 'POST', body);
      await loadMe();
      location.hash = { patient: '#/cabinet', doctor: '#/doctor', admin: '#/admin' }[me.role];
    } catch (e) { $('#msg').textContent = e.message; }
  };
}

// cabinet — личный кабинет пациента: записи (отмена и перенос), отзывы и зубная формула (только просмотр).
async function cabinet() {
  const list = await api('/appointments/my');
  app.innerHTML = `<h2>Мои записи</h2><table><tr><th>Дата</th><th>Врач</th><th>Статус</th><th></th></tr>${list.map(a => `<tr>
    <td>${fmt(a.starts_at)}</td><td>${esc(a.doctor)} (${esc(a.specialization)})</td><td>${APPT[a.status]}</td><td>
    ${a.status === 'scheduled' ? `<button class="secondary" data-resched="${a.id}" data-doc="${a.doctor_id}" data-minutes="${Math.round((new Date(a.ends_at) - new Date(a.starts_at)) / 60000)}">Перенести</button>
      <button class="danger" data-cancel="${a.id}">Отменить</button>` : ''}
    ${a.status === 'completed' && !a.has_review ? `<button data-review="${a.id}">Оставить отзыв</button>` : ''}</td></tr>`).join('')}</table>
    <div id="resched"></div><div class="msg" id="msg"></div><h2>Моя зубная формула</h2><div id="teeth"></div>`;
  app.querySelectorAll('[data-cancel]').forEach(b => b.onclick = async () => {
    try { await api(`/appointments/${b.dataset.cancel}/cancel`, 'POST'); cabinet(); } catch (e) { $('#msg').textContent = e.message; }
  });
  app.querySelectorAll('[data-resched]').forEach(b => b.onclick = () => reschedulePanel(+b.dataset.resched, +b.dataset.doc, +b.dataset.minutes));
  app.querySelectorAll('[data-review]').forEach(b => b.onclick = async () => {
    const rating = +prompt('Оценка от 1 до 5');
    if (!rating) return;
    const comment = prompt('Комментарий (необязательно)') || '';
    try { await api('/reviews', 'POST', { appointment_id: +b.dataset.review, rating, comment }); cabinet(); }
    catch (e) { $('#msg').textContent = e.message; }
  });
  await teethBlock($('#teeth'), me.patient_id, false);
}

// reschedulePanel показывает выбор новой даты и свободных слотов врача для переноса записи.
function reschedulePanel(apptId, doctorId, minutes) {
  const box = $('#resched');
  box.innerHTML = `<div class="panel form"><h3>Перенос записи</h3><label>Новая дата</label>
    <input type="date" id="rdate" min="${today()}" value="${today()}"><div class="slots" id="rslots"></div><div class="msg" id="rmsg"></div></div>`;
  const load = async () => {
    const list = await api(`/doctors/${doctorId}/slots?date=${$('#rdate').value}&minutes=${minutes}`);
    $('#rslots').innerHTML = list.length
      ? list.map(t => `<button data-t="${t}">${new Date(t).toLocaleTimeString('ru-RU', { timeZone: 'Europe/Samara', hour: '2-digit', minute: '2-digit' })}</button>`).join('')
      : '<p>На эту дату свободного времени нет.</p>';
    $('#rslots').querySelectorAll('button').forEach(b => b.onclick = async () => {
      try { await api(`/appointments/${apptId}/reschedule`, 'POST', { starts_at: b.dataset.t }); cabinet(); }
      catch (e) { $('#rmsg').textContent = e.message; load(); }
    });
  };
  $('#rdate').onchange = load;
  load();
}

// doctorView — приёмы врача на день, карта приёма и редактируемая зубная формула.
async function doctorView() {
  app.innerHTML = `<h2>Приёмы</h2><div class="form"><input type="date" id="day" value="${today()}"></div>
    <div id="list"></div><div id="visit"></div>`;
  const load = async () => {
    const list = await api('/appointments/day?date=' + $('#day').value);
    $('#list').innerHTML = `<table><tr><th>Время</th><th>Пациент</th><th>Статус</th><th></th></tr>${list.map(a => `<tr>
      <td>${new Date(a.starts_at).toLocaleTimeString('ru-RU', { timeZone: 'Europe/Samara', hour: '2-digit', minute: '2-digit' })}</td>
      <td>${esc(a.patient)}</td><td>${APPT[a.status]}</td><td>${a.status === 'scheduled' || a.status === 'completed' ? `<button data-id="${a.id}" data-p="${a.patient_id}" data-n="${esc(a.patient)}" data-status="${a.status}">Открыть</button>` : ''}</td></tr>`).join('')}</table>`;
    $('#list').querySelectorAll('button').forEach(b => b.onclick = () => openVisit(+b.dataset.id, +b.dataset.p, b.dataset.n, load, b.dataset.status === 'scheduled'));
    $('#visit').innerHTML = '';
  };
  $('#day').onchange = load;
  load();
}

// openVisit показывает форму карты приёма и редактируемую зубную формулу пациента.
async function openVisit(apptId, patientId, name, reload, editable) {
  const services = await api('/services');
  const box = $('#visit');
  box.innerHTML = `<h2>Пациент: ${esc(name)}</h2><div id="teeth"></div>
    <div class="panel form" id="visit-form" style="max-width:none"><h3>Карта приёма</h3>
    <label>Жалобы</label><textarea id="c" rows="2"></textarea><label>Диагноз</label><textarea id="d" rows="2"></textarea>
    <label>Заметки</label><textarea id="n" rows="2"></textarea><h4>Оказанные услуги</h4><div id="items"></div>
    <p><button class="secondary" id="add">+ Добавить услугу</button></p>
    <p><button id="save">Сохранить и завершить приём</button></p><div class="msg" id="msg"></div></div>`;
  await teethBlock($('#teeth'), patientId, editable);
  if (!editable) {
    $('#visit-form').innerHTML = '<p>Приём завершён. Доступна история лечения зубов.</p>';
    return;
  }
  const items = $('#items');
  $('#add').onclick = () => {
    const row = document.createElement('div'); row.className = 'row';
    row.innerHTML = `<select>${services.map(s => `<option value="${s.id}">${esc(s.name)} — ${s.price} ₽</option>`).join('')}</select>
      <input type="number" placeholder="Зуб (FDI)" min="11" max="48">`;
    items.appendChild(row);
  };
  $('#save').onclick = async () => {
    const rows = [...items.children].map(r => ({ service_id: +r.querySelector('select').value, tooth_number: r.querySelector('input').value ? +r.querySelector('input').value : null }));
    try {
      await api(`/appointments/${apptId}/record`, 'POST', { complaints: $('#c').value, diagnosis: $('#d').value, notes: $('#n').value, items: rows });
      $('#msg').className = 'msg ok'; $('#msg').textContent = 'Сохранено';
      await reload();
    } catch (e) { $('#msg').textContent = e.message; }
  };
}

// ---------- Панель администратора ----------

let adminWs = null; // активное соединение веб-сокета страницы «Расписание»
const DAYS = ['Понедельник', 'Вторник', 'Среда', 'Четверг', 'Пятница', 'Суббота', 'Воскресенье'];

// closeWs закрывает веб-сокет администратора при уходе со страницы.
function closeWs() {
  if (adminWs) { adminWs.onclose = null; adminWs.close(); adminWs = null; }
}

// admin рисует панель администратора с вкладками: расписание, врачи, услуги, статистика.
async function admin(tab = 'schedule') {
  closeWs();
  const tabs = [['schedule', 'Расписание'], ['doctors', 'Врачи'], ['services', 'Услуги'], ['stats', 'Статистика']];
  app.innerHTML = `<h2>Администрирование</h2><div class="tabs">${tabs.map(([k, t]) =>
    `<button class="${k === tab ? '' : 'secondary'}" data-tab="${k}">${t}</button>`).join('')}</div><div id="tab"></div>`;
  app.querySelectorAll('[data-tab]').forEach(b => b.onclick = () => admin(b.dataset.tab));
  const box = $('#tab');
  if (tab === 'schedule') await adminSchedule(box);
  else if (tab === 'doctors') await adminDoctors(box);
  else if (tab === 'services') await adminServices(box);
  else await adminStats(box);
}

// adminSchedule показывает записи на день и ленту событий; лента хранится в базе и обновляется по веб-сокету.
async function adminSchedule(box) {
  box.innerHTML = `<div class="row" style="max-width:420px"><input type="date" id="adate" value="${today()}">
    <span id="wsState" class="ws off">подключение…</span></div><div id="alist"></div>
    <h3>События в реальном времени</h3><p class="hint">Нажмите на событие, чтобы открыть запись в таблице.</p>
    <ul class="feed" id="feed"><li class="empty">Пока нет событий.</li></ul><div class="msg" id="msg"></div>`;
  let focusId = null; // запись, выбранная в ленте событий
  const load = async () => {
    const list = await api('/admin/appointments?date=' + $('#adate').value);
    $('#alist').innerHTML = list.length ? `<table><tr><th>Время</th><th>Пациент</th><th>Врач</th><th>Статус</th><th></th></tr>${list.map(a => `<tr id="ap-${a.id}" class="${a.id === focusId ? 'hl' : ''}">
      <td>${new Date(a.starts_at).toLocaleTimeString('ru-RU', { timeZone: 'Europe/Samara', hour: '2-digit', minute: '2-digit' })}</td><td>${esc(a.patient)}</td>
      <td>${esc(a.doctor)}</td><td>${APPT[a.status]}</td>
      <td>${a.status === 'scheduled' ? `<button class="danger" data-cancel="${a.id}">Отменить</button>` : ''}</td></tr>`).join('')}</table>`
      : '<p>На эту дату записей нет.</p>';
    $('#alist').querySelectorAll('[data-cancel]').forEach(b => b.onclick = async () => {
      try { await api(`/appointments/${b.dataset.cancel}/cancel`, 'POST'); load(); } catch (e) { $('#msg').textContent = e.message; }
    });
    const row = focusId && $('#ap-' + focusId);
    if (row) row.scrollIntoView({ block: 'center' });
  };
  // eventLine строит строку ленты: время события, что случилось, кто, к какому врачу и на какое время.
  const eventLine = ev => {
    const li = document.createElement('li');
    li.className = 'ev';
    li.innerHTML = `<span class="t">${fmt(ev.at)}</span> — <b>${esc(ev.message)}</b>${ev.patient
      ? `: ${esc(ev.patient)} → ${esc(ev.doctor)}, приём ${fmt(ev.starts_at)}` : ''} <small>(запись №${ev.appointment_id})</small>`;
    li.onclick = async () => {
      if (!ev.appointment_id) return;
      focusId = ev.appointment_id;
      $('#adate').value = new Date(ev.starts_at).toLocaleDateString('sv-SE', { timeZone: 'Europe/Samara' });
      await load();
    };
    return li;
  };
  await load();
  $('#adate').onchange = () => { focusId = null; load(); };
  const state = $('#wsState'), feed = $('#feed');
  // История событий хранится в базе: подгружаем последние записи, чтобы лента не пропадала после обновления страницы.
  try {
    const past = await api('/admin/events?limit=50');
    if (past.length) feed.innerHTML = '';
    past.forEach(ev => feed.append(eventLine(ev)));
  } catch (e) { $('#msg').textContent = e.message; }
  adminWs = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/api/ws`);
  adminWs.onopen = () => { state.textContent = '● подключено'; state.className = 'ws on'; };
  adminWs.onclose = () => { state.textContent = '○ нет связи'; state.className = 'ws off'; };
  adminWs.onmessage = e => {
    const ev = JSON.parse(e.data);
    feed.querySelector('.empty')?.remove();
    feed.prepend(eventLine(ev));
    load();
  };
}

// adminDoctors показывает врачей и позволяет добавлять, менять, удалять их и править график.
async function adminDoctors(box) {
  const [doctors, specs] = await Promise.all([api('/doctors'), api('/specializations')]);
  box.innerHTML = `<table><tr><th>Врач</th><th>Специализация</th><th>Стаж</th><th></th></tr>${doctors.map(d => `<tr>
    <td>${esc(d.name)}</td><td>${esc(d.specialization)}</td><td>${d.experience}</td><td>
    <button data-edit="${d.id}">Изменить</button> <button class="secondary" data-sch="${d.id}">График</button>
    <button class="danger" data-del="${d.id}">Удалить</button></td></tr>`).join('')}</table>
    <p><button id="addDoc">+ Добавить врача</button></p><div id="form"></div><div class="msg" id="msg"></div>`;
  const msg = $('#msg');
  const opts = sel => specs.map(s => `<option value="${s.id}" ${s.id === sel ? 'selected' : ''}>${esc(s.name)}</option>`).join('');
  const form = d => {
    $('#form').innerHTML = `<div class="panel form"><h3>${d ? 'Изменить врача' : 'Новый врач'}</h3>
      ${d ? '' : '<label>ФИО</label><input id="f-name"><label>Email</label><input id="f-email" type="email"><label>Пароль</label><input id="f-pass" type="password"><label>Телефон</label><input id="f-phone">'}
      <label>Специализация</label><select id="f-spec">${opts(d && d.specialization_id)}</select>
      <label>Стаж, лет</label><input id="f-exp" type="number" min="0" value="${d ? d.experience : 0}">
      <label>Описание</label><textarea id="f-bio" rows="2">${d ? esc(d.bio) : ''}</textarea>
      <p><button id="f-save">Сохранить</button></p></div>`;
    $('#f-save').onclick = async () => {
      try {
        const body = { specialization_id: +$('#f-spec').value, experience: +$('#f-exp').value, bio: $('#f-bio').value };
        if (d) await api(`/admin/doctors/${d.id}`, 'PUT', body);
        else await api('/admin/doctors', 'POST', { ...body, full_name: $('#f-name').value, email: $('#f-email').value, password: $('#f-pass').value, phone: $('#f-phone').value });
        adminDoctors(box);
      } catch (e) { msg.className = 'msg'; msg.textContent = e.message; }
    };
  };
  $('#addDoc').onclick = () => form(null);
  box.querySelectorAll('[data-edit]').forEach(b => b.onclick = () => form(doctors.find(d => d.id === +b.dataset.edit)));
  box.querySelectorAll('[data-sch]').forEach(b => b.onclick = () =>
    scheduleEditor($('#form'), +b.dataset.sch, doctors.find(d => d.id === +b.dataset.sch).name, msg));
  box.querySelectorAll('[data-del]').forEach(b => b.onclick = async () => {
    if (!confirm('Удалить врача?')) return;
    try { await api(`/admin/doctors/${b.dataset.del}`, 'DELETE'); adminDoctors(box); } catch (e) { msg.className = 'msg'; msg.textContent = e.message; }
  });
}

// scheduleEditor показывает рабочие часы врача по дням недели и сохраняет их целиком.
async function scheduleEditor(el, doctorId, name, msg) {
  const rows = await api(`/admin/doctors/${doctorId}/schedule`);
  const by = Object.fromEntries(rows.map(r => [r.weekday, r]));
  el.innerHTML = `<div class="panel form" style="max-width:520px"><h3>График: ${esc(name)}</h3>
    <p class="hint">Оставьте поля пустыми, чтобы отметить выходной.</p>
    ${DAYS.map((d, i) => `<div class="row"><span style="flex:1.3">${d}</span>
      <input type="time" data-s="${i + 1}" value="${by[i + 1] ? by[i + 1].start : ''}">
      <input type="time" data-e="${i + 1}" value="${by[i + 1] ? by[i + 1].end : ''}"></div>`).join('')}
    <p><button id="sch-save">Сохранить график</button></p></div>`;
  $('#sch-save').onclick = async () => {
    const days = [];
    for (let w = 1; w <= 7; w++) {
      const s = el.querySelector(`[data-s="${w}"]`).value, e = el.querySelector(`[data-e="${w}"]`).value;
      if (s && e) days.push({ weekday: w, start: s, end: e });
    }
    try { await api(`/admin/doctors/${doctorId}/schedule`, 'PUT', { days }); msg.className = 'msg ok'; msg.textContent = 'График сохранён'; }
    catch (e) { msg.className = 'msg'; msg.textContent = e.message; }
  };
}

// adminServices показывает прайс и позволяет добавлять, менять и удалять услуги.
async function adminServices(box) {
  const [services, specs] = await Promise.all([api('/services'), api('/specializations')]);
  box.innerHTML = `<table><tr><th>Услуга</th><th>Время</th><th>Цена</th><th></th></tr>${services.map(s => `<tr>
    <td>${esc(s.name)}</td><td>${s.duration_min} мин</td><td>${s.price} ₽</td><td>
    <button data-edit="${s.id}">Изменить</button> <button class="danger" data-del="${s.id}">Удалить</button></td></tr>`).join('')}</table>
    <p><button id="addSrv">+ Добавить услугу</button></p><div id="form"></div><div class="msg" id="msg"></div>`;
  const msg = $('#msg');
  const form = s => {
    $('#form').innerHTML = `<div class="panel form"><h3>${s ? 'Изменить услугу' : 'Новая услуга'}</h3>
      <label>Название</label><input id="s-name" value="${s ? esc(s.name) : ''}">
      <label>Цена, ₽</label><input id="s-price" type="number" min="0" value="${s ? s.price : 0}">
      <label>Длительность, мин</label><input id="s-dur" type="number" min="1" value="${s ? s.duration_min : 30}">
      <label>Специализация (необязательно)</label><select id="s-spec"><option value="">—</option>${specs.map(p => `<option value="${p.id}">${esc(p.name)}</option>`).join('')}</select>
      <p><button id="s-save">Сохранить</button></p></div>`;
    $('#s-save').onclick = async () => {
      const body = { name: $('#s-name').value, price: +$('#s-price').value, duration_min: +$('#s-dur').value, specialization_id: $('#s-spec').value ? +$('#s-spec').value : null };
      try { await api(s ? `/admin/services/${s.id}` : '/admin/services', s ? 'PUT' : 'POST', body); adminServices(box); }
      catch (e) { msg.textContent = e.message; }
    };
  };
  $('#addSrv').onclick = () => form(null);
  box.querySelectorAll('[data-edit]').forEach(b => b.onclick = () => form(services.find(s => s.id === +b.dataset.edit)));
  box.querySelectorAll('[data-del]').forEach(b => b.onclick = async () => {
    if (!confirm('Удалить услугу?')) return;
    try { await api(`/admin/services/${b.dataset.del}`, 'DELETE'); adminServices(box); } catch (e) { msg.textContent = e.message; }
  });
}

// adminStats показывает простую статистику клиники.
async function adminStats(box) {
  const s = await api('/admin/stats');
  box.innerHTML = `<div class="cards">
    <div class="card"><h3>${s.patients}</h3>пациентов</div><div class="card"><h3>${s.doctors}</h3>врачей</div>
    <div class="card"><h3>${s.revenue} ₽</h3>выручка по оказанным услугам</div></div>
    <h2>Записи по статусам</h2><table>${s.appointments.map(a => `<tr><td>${APPT[a.status]}</td><td>${a.count}</td></tr>`).join('')}</table>`;
}

// router выбирает страницу по hash и проверяет доступ по роли.
async function router() {
  const [path, query] = (location.hash.slice(1) || '/').split('?');
  const params = new URLSearchParams(query || '');
  closeWs();
  try {
    if (path === '/logout') { await api('/logout', 'POST'); me = null; renderNav(); location.hash = '#/'; return; }
    const need = { '/cabinet': 'patient', '/doctor': 'doctor', '/admin': 'admin' }[path];
    if (need && (!me || me.role !== need)) { location.hash = '#/login'; return; }
    if (path === '/') await home();
    else if (path === '/book') await book(params);
    else if (path === '/login') authForm(false);
    else if (path === '/register') authForm(true);
    else if (path === '/cabinet') await cabinet();
    else if (path === '/doctor') await doctorView();
    else if (path === '/admin') await admin();
    else app.innerHTML = '<h2>Страница не найдена</h2>';
  } catch (e) { app.innerHTML = `<div class="msg">${esc(e.message)}</div>`; }
}

window.addEventListener('hashchange', router);
loadMe().then(router);
