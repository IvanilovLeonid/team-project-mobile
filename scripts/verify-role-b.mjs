// Run only against an isolated local role B test database.
import assert from 'node:assert/strict'
import { randomUUID, randomInt } from 'node:crypto'
const port = Number(process.argv[2] || 8080)
const root = 'http://127.0.0.1:' + port + '/api/v1'
let requests = 0
async function request(path, expected, headers={}, body, method=body ? 'POST' : 'GET') {
  const res = await fetch(root + path, { method, headers: { 'Content-Type': 'application/json', ...headers }, body: JSON.stringify(body), signal: AbortSignal.timeout(20000) })
  const text = await res.text()
  const label = method + ' ' + path + ' -> ' + res.status
  assert([expected].flat().includes(res.status), label + ' ' + text.slice(0,200))
  assert(res.headers.get('x-request-id'), label)
  const data = JSON.parse(text)
  if (res.status >= 400) {
    assert(data.message && data.code, label)
    assert.equal(data.request_id, res.headers.get('x-request-id'))
  }
  ++requests
  return { data, status: res.status, headers: res.headers }
}
async function register() {
  const res = await request('/auth/register', 201, {}, {email: randomUUID()+'@example.org',password:randomUUID()})
  const Cookie = res.headers.getSetCookie().map(s => s.split(';')[0]).join('; ')
  assert(Cookie.includes('sid=') && Cookie.includes('csrf=') && res.data.csrf_token)
  return {Cookie, 'X-CSRF-Token':res.data.csrf_token}
}
const now = Date.now()
const offset = randomInt(100, 20000)
const date = n => new Date(now + 86400000 * n).toISOString().slice(0,10)
const an = (start=0, end=2, guests=2) => ({ start_date:date(offset + start), end_date:date(offset + end), guests })
const booking = { room_id:203, ...an() }
const search = async (q, status=200) => (await request('/rooms?' + new URLSearchParams(q),status)).data
const mine = async user => (await request('/bookings',200,user)).data.bookings
const book = (user, body, status, key=randomUUID()) => request('/bookings',status, {...user,...(key?{'Idempotency-Key':key}:{})}, body)
const cancel = (user, id, status=200) => request('/bookings/'+id+'/cancel',status,user,undefined,'POST')
const a = await register(), b = await register()
const cat = await search(an(0,2,1))
assert.equal(cat.nights,2)
assert.deepEqual(cat.rooms.map(r=>r.room_number).sort(),[101,203,204,302,305,401,402])
assert.deepEqual((await search(an(0,365,4))).rooms.map(r=>r.room_number).sort(), [204,402])
const standard = {...an(), type:'Стандарт'}
assert.deepEqual((await search(standard)).rooms,[{room_number:203,capacity:2,type:'Стандарт',price:4200}])
for (const invalid of [an(0,0),an(0,366),an(1,0),an(0,2,0),an(0,2,5),{...an(),start_date:date(-1)},{...an(),end_date:'2030-02-29'}]) {
  await search(invalid,422)
  await book(a,{...booking,...invalid},422)
}
console.log('PASS room catalogue, filters, invalid dates and guests')
await request('/bookings',401)
await book({},booking,401)
await book({Cookie:a.Cookie},booking,403)
await book(a,booking,[400,422],null)
await book(a,{...booking,total:1},400)
await book(a,{...booking,guests:3},422)
await book(a,{...booking,room_id:999},404)
const key = randomUUID()
const one = (await book(a,booking,201,key)).data
assert.deepEqual(one,{...booking,id:one.id,status:'active',total:8400})
assert(one.id)
assert.deepEqual((await book(a,booking,200,key)).data,one)
await book(a,{...booking,guests:1},409,key)
assert.deepEqual(await mine(a),[one])
assert.deepEqual(await mine(b),[])
await cancel(b,one.id,404)
await cancel({Cookie:a.Cookie},one.id,403)
assert.deepEqual((await search(standard)).rooms,[])
for (const [s,e] of [[-1,1],[0,2],[1,3],[-1,3],[0,1]]) {
  await book(b,{room_id:203,...an(s,e)},409)
}
const adj = (await book(b,{room_id:203,...an(2,3)},201,key)).data
assert.equal(adj.total,4200)
assert.equal((await cancel(a,one.id)).data.status,'cancelled')
assert.equal((await search(standard)).rooms.length,1)
await cancel(b,adj.id)
console.log('PASS auth, ownership, CSRF, pricing, idempotency, overlaps, adjacency and release')
const race = await Promise.all(Array.from({length:20},(_,i)=>book([a,b][i%2],booking,[201,409])))
assert.equal(race.filter(r=>r.status===201).length,1)
assert.equal(race.filter(r=>r.status===409).length,19)
const winner = race.findIndex(r=>r.status===201)
await cancel([a,b][winner%2],race[winner].data.id)
console.log('PASS 20 parallel requests across two accounts, 1 created, 19 conflicts')
const groupKey = randomUUID()
const group = await Promise.all(Array.from({length:10},()=>book(a,{room_id:204,...an(0,365,4)},[201,200],groupKey)))
assert.equal(group.filter(r=>r.status===201).length,1)
assert.equal(new Set(group.map(r=>r.data.id)).size,1)
assert.equal(group[0].data.total,365*7200)
await cancel(a,group[0].data.id)
console.log('PASS 10 parallel retries with one key, 365 nights, 4 guests')
if (process.argv.includes('--today')) {
  const today = (await book(a,{room_id:101,start_date:date(0),end_date:date(1),guests:1},201)).data
  await cancel(a,today.id,409)
  console.log('PASS cancellation on arrival date denied')
}
console.log('PASS',requests,'requests')
