export class APIError extends Error {
  constructor(response, body) {
    const seconds = Number(response.headers.get('Retry-After'));
    const messages = {
      403: 'Запрос отклонён. Обновите страницу и войдите снова.',
      429: 'Слишком много попыток. ' + (seconds > 0 ? 'Повторите через ' + seconds + ' с.' : 'Попробуйте позже.')
    };
    super(messages[response.status] || body.message || 'Ошибка сервера. Попробуйте ещё раз.');
    this.status = response.status;
    this.code = body.code;
  }
}

// Bind mutations to this tab's session, even if another tab switches accounts.
let csrf;

async function request(path, data, key) {
  const headers = {Accept: 'application/json'};
  const method = data === undefined ? 'GET' : 'POST';
  if (method === 'POST') {
    headers['Content-Type'] = 'application/json';
    if (csrf) headers['X-CSRF-Token'] = csrf;
    if (key) headers['Idempotency-Key'] = key;
  }
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 15000);
  try {
    const response = await fetch('/api/v1/' + path, {
      method, headers, body: JSON.stringify(data), credentials: 'same-origin',
      cache: 'no-store', redirect: 'error', signal: controller.signal
    });
    if (response.status === 401 || path === 'auth/logout' && response.ok) csrf = undefined;
    if (response.status === 204) return;
    if (!response.ok) throw new APIError(response, await response.json().catch(() => ({})));
    const body = await response.json();
    if (path.startsWith('auth/')) csrf = body.csrf_token;
    return body;
  } finally {
    clearTimeout(timer);
  }
}

export const api = {
  me: () => request('auth/me'),
  login: data => request('auth/login', data),
  register: data => request('auth/register', data),
  logout: () => request('auth/logout', {}),
  rooms: stay => request('rooms?' + new URLSearchParams(stay)),
  bookings: () => request('bookings'),
  book: (data, key) => request('bookings', data, key),
  cancel: id => request('bookings/' + encodeURIComponent(id) + '/cancel', {})
};
