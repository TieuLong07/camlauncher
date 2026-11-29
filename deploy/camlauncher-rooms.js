import { DurableObject } from 'cloudflare:workers'

const lease = 75_000
const shards = 4
const hex = bytes => Array.from(new Uint8Array(bytes), n => n.toString(16).padStart(2, '0')).join('')
const random = length => hex(crypto.getRandomValues(new Uint8Array(length)))
const fail = (error, status) => ({ error, status })
const text = new TextEncoder()

async function passwordHash(password, salt) {
  if (!password) return ''
  const key = await crypto.subtle.importKey('raw', text.encode(password), 'PBKDF2', false, ['deriveBits'])
  return hex(await crypto.subtle.deriveBits({ name: 'PBKDF2', hash: 'SHA-256', iterations: 100000, salt: text.encode(salt) }, key, 256))
}

// A room always belongs to one shard. All membership checks and writes on that
// shard use synchronous SQLite calls, including admission to the final slot.
export class Directory extends DurableObject {
  constructor(ctx, env) {
    super(ctx, env)
    this.sql = ctx.storage.sql
    this.sql.exec('CREATE TABLE IF NOT EXISTS rooms (id TEXT PRIMARY KEY, public INTEGER, expires INTEGER, data TEXT)')
  }

  list() {
    return this.sql.exec('SELECT data FROM rooms WHERE public=1 AND expires>? ORDER BY expires DESC LIMIT 50', Date.now())
      .toArray().map(row => this.summary(JSON.parse(row.data)))
  }

  summary(room) {
    return { id: room.id, public: room.public, capacity: room.capacity, locked: !!room.hash,
      count: room.members.filter(m => m.expires > Date.now()).length, creator: room.members[0].name }
  }

  async action(op, id, body) {
    const read = () => {
      const row = this.sql.exec('SELECT data FROM rooms WHERE id=? AND expires>?', id, Date.now()).toArray()[0]
      return row && JSON.parse(row.data)
    }
    let room = read()
    if (op === 'create' && room) return fail('Vui lòng thử tạo lại phòng.', 409)
    if (op !== 'create' && !room) return fail('Phòng đã đóng hoặc sai ID.', 404)
    if (op === 'create' || op === 'join') {
      const salt = op === 'create' ? random(16) : room.salt
      const hash = await passwordHash(body.password, salt)
      room = read()
      if (op === 'create') {
        if (room) return fail('Vui lòng thử tạo lại phòng.', 409)
        room = { id, public: body.public, capacity: body.capacity, salt, hash, members: [] }
      } else {
        if (!room) return fail('Phòng đã đóng.', 404)
        if (hash !== room.hash) return fail('Mật khẩu phòng không đúng.', 403)
      }
    }
    room.members = room.members.filter(m => m.expires > Date.now())
    let me
    if (op === 'create' || op === 'join') {
      if (room.members.length >= room.capacity) return fail('Phòng đã đủ người.', 409)
      if (room.members.some(m => m.ip === body.ip)) return fail('Nút CamTunnel này đã vào phòng.', 409)
      me = { id: random(12), token: random(32), name: body.name, ip: body.ip, world: false, links: {} }
      for (const m of room.members) m.links[me.id] = me.links[m.id] = random(24)
      room.members.push(me)
    } else {
      me = room.members.find(m => m.token === body.token)
      if (!me) return fail('Phiên CamTunnel đã kết thúc.', 401)
      if (op === 'leave' && me === room.members[0]) {
        this.sql.exec('DELETE FROM rooms WHERE id=?', id)
        return {}
      }
      if (op === 'leave') room.members = room.members.filter(m => m !== me)
      else me.world = body.world === true
    }
    const ids = new Set(room.members.map(m => m.id))
    for (const m of room.members) for (const peer of Object.keys(m.links)) if (!ids.has(peer)) delete m.links[peer]
    me.expires = Date.now() + lease
    this.sql.exec('INSERT OR REPLACE INTO rooms VALUES (?,?,?,?)', id, Number(room.public), room.members[0].expires, JSON.stringify(room))
    if (op === 'create' && await this.ctx.storage.getAlarm() === null) await this.ctx.storage.setAlarm(Date.now() + lease)
    if (op === 'leave') return {}
    return { ...this.summary(room), self: me.id, token: me.token, owner: me === room.members[0],
      peers: room.members.map(m => ({ id: m.id, name: m.name, world: m.world, ip: m.ip, key: me.links[m.id] || '' })) }
  }

  async alarm() {
    this.sql.exec('DELETE FROM rooms WHERE expires<=?', Date.now())
    if (this.sql.exec('SELECT id FROM rooms LIMIT 1').toArray().length) await this.ctx.storage.setAlarm(Date.now() + lease)
  }
}

export default {
  async fetch(request, env) {
    const reply = result => Response.json(result, { status: result.status || 200, headers: { 'Cache-Control': 'no-store' } })
    const path = new URL(request.url).pathname
    const shard = i => env.DIRECTORY.getByName('rooms-' + i)
    if (request.method === 'GET' && path === '/v1/public') {
      const lists = await Promise.all(Array.from({ length: shards }, (_, i) => shard(i).list()))
      return reply(lists.flat())
    }
    const match = /^\/v1\/(create|join|sync|leave)$/.exec(path)
    if (!match || request.method !== 'POST') return reply(fail('Không tìm thấy.', 404))
    const op = match[1]
    const admission = op === 'create' || op === 'join'
    if (admission && !(await env.ADMISSION.limit({ key: request.headers.get('CF-Connecting-IP') || 'local' })).success)
      return reply(fail('Thử lại sau một phút.', 429))
    if (Number(request.headers.get('content-length') || Infinity) > 4096) return reply(fail('Yêu cầu quá lớn.', 413))
    const body = await request.json().catch(() => null)
    if (!body || typeof body !== 'object') return reply(fail('Yêu cầu không hợp lệ.', 400))
    const id = op === 'create' ? random(8).toUpperCase() : body.id
    if (typeof id !== 'string' || !/^[0-9A-F]{16}$/.test(id)) return reply(fail('ID phòng không hợp lệ.', 400))
    if (op === 'create' && (!Number.isInteger(body.capacity) || body.capacity < 2 || body.capacity > 16 || typeof body.public !== 'boolean'))
      return reply(fail('Chọn phòng từ 2 đến 16 người.', 400))
    if (admission) {
      const ip = typeof body.ip === 'string' && body.ip.split('.')
      if (!ip || ip.length !== 4 || !ip.every(n => /^\d{1,3}$/.test(n) && Number(n) <= 255) || ip[0] !== '100' || +ip[1] < 64 || +ip[1] > 127 ||
          typeof body.password !== 'string' || body.password.length > 128 || typeof body.name !== 'string' || !/^[\p{L}\p{N}_ .-]{1,32}$/u.test(body.name))
        return reply(fail('Thông tin vào phòng không hợp lệ.', 400))
    } else if (typeof body.token !== 'string' || !/^[a-f0-9]{64}$/.test(body.token)) return reply(fail('Phiên không hợp lệ.', 401))
    return reply(await shard(parseInt(id[0], 16) % shards).action(op, id, body))
  }
}
