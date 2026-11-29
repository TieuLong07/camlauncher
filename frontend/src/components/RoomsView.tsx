import { useEffect, useState } from 'react';
import { Check, Copy, LockKeyhole, RefreshCw } from 'lucide-react';
import { CreateRoom, GetFriendRoom, JoinRoom, ListRooms, StopFriendRoom } from '../../wailsjs/go/main/App';
import { ClipboardSetText } from '../../wailsjs/runtime/runtime';

type Status = Awaited<ReturnType<typeof GetFriendRoom>>;
type Directory = Awaited<ReturnType<typeof ListRooms>>;

function CopyButton({ value, label, primary, onError }: { value: string; label: string; primary?: boolean; onError: (message: string) => void }) {
  const [copied, setCopied] = useState('');
  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(''), 2000);
    return () => clearTimeout(timer);
  }, [copied]);
  const copy = async () => {
    try {
      if (await ClipboardSetText(value)) { setCopied(value); return; }
    } catch { /* The adjacent read-only input also supports manual copying. */ }
    onError('Hãy chọn địa chỉ hoặc ID rồi nhấn Ctrl+C.');
  };
  return <button className={primary ? 'cam-button cam-primary' : 'cam-button'} onClick={() => void copy()}>
    {copied === value ? <Check size={15}/> : <Copy size={15}/>}<span aria-live="polite">{copied === value ? 'Đã sao chép' : label}</span>
  </button>;
}

export function RoomsView() {
  const [room, setRoom] = useState<Status | null>(null);
  const [rooms, setRooms] = useState<Directory>([]);
  const [listing, setListing] = useState('Đang tải danh sách…');
  const [id, setID] = useState('');
  const [password, setPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [visibility, setVisibility] = useState('private');
  const [capacity, setCapacity] = useState(4);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState('');
  useEffect(() => {
    let active = true;
    const refresh = async () => {
      try { const status = await GetFriendRoom(); if (active) setRoom(status); }
      catch (err) { if (active) setNotice(String(err)); }
    };
    void refresh();
    const timer = setInterval(refresh, 1500);
    return () => { active = false; clearInterval(timer); };
  }, []);
  const [revision, setRevision] = useState(0);
  const joined = Boolean(room?.id);
  useEffect(() => {
    if (joined) return;
    let active = true;
    const refresh = async () => {
      try {
        const result = await ListRooms();
        if (active) { setRooms(result || []); setListing(''); }
      } catch (err) { if (active) setListing(String(err)); }
    };
    void refresh();
    const timer = setInterval(refresh, 20000);
    return () => { active = false; clearInterval(timer); };
  }, [revision, joined]);

  const act = async (fn: () => Promise<void>) => {
    setBusy(true); setNotice('');
    try { await fn(); setRoom(await GetFriendRoom()); setPassword(''); setNewPassword(''); }
    catch (err) { setNotice(String(err)); }
    finally { setBusy(false); }
  };
  const pending = busy || room?.starting || !room;
  const members = room?.members ?? [];
  const worlds = members.filter(member => member.world);
  return <main className="rooms-view">
    <header className="instance-header"><div><h1>CamTunnel</h1>
      <p>LAN cho Minecraft Java · Vào phòng trước, mở game khi sẵn sàng.</p></div></header>
    {(notice || room?.notice) && <p role="status" className="launcher-notice">{notice || room?.notice}</p>}
    {room?.id ? <>
      <section className="room-card room-summary">
        <div><h2>Phòng của {room.creator}</h2><p>{room.public ? 'Công khai' : 'Riêng tư'}{room.locked ? ' · Có mật khẩu' : ''}</p></div>
        <div className="room-invite">
          <label>ID mời bạn bè<input readOnly value={room.id} onFocus={e => e.target.select()}/></label>
          <CopyButton value={room.id} label="Sao chép ID" onError={setNotice}/>
        </div>
      </section>
      <div className="room-workspace">
        <section className="room-card room-worlds">
          <h2>World đang mở</h2>
          {worlds.length === 0 && <p>Chưa có world nào. Thành viên muốn host hãy mở world bằng CamLauncher rồi bật <strong>Open to LAN</strong> trong game.</p>}
          {worlds.map(m => <div className="room-world" key={m.ip}>
            <h3>{m.self ? 'World của bạn' : `World của ${m.name}`}</h3>
            {m.self ? <p>Bạn đang mở LAN{room.localWorldPort > 0 && <> ở cổng <code>{room.localWorldPort}</code></>}. Mỗi người bạn sẽ thấy địa chỉ để vào world trên CamLauncher của họ.</p>
              : m.address ? <>
                <label>Địa chỉ Minecraft trên máy bạn<input readOnly value={m.address} onFocus={e => e.target.select()}/></label>
                <CopyButton value={m.address} label="Sao chép IP:port" primary onError={setNotice}/>
              </> : <p>Chưa có địa chỉ kết nối. CamTunnel sẽ thử mở lại cổng trên máy bạn.</p>}
          </div>)}
          <div className="room-guide">
            <h3>Mở world cho bạn bè</h3>
            <p>Mở Minecraft Java từ CamLauncher, vào <strong>Singleplayer</strong> và mở world. Nhấn <strong>Esc → Open to LAN → Start LAN World</strong>. Giữ world và CamLauncher đang chạy.</p>
            <h3>Vào world của bạn bè</h3>
            <p>Dùng cùng phiên bản Minecraft và modpack. Sao chép <strong>IP:port</strong> ở world muốn vào, mở <strong>Multiplayer → Direct Connection</strong>, dán cả địa chỉ vào <strong>Server Address</strong> rồi nhấn <strong>Join Server</strong>.</p>
            <p>Nếu danh sách LAN đã hiện <strong>CamTunnel · tên người chơi</strong>, bạn cũng có thể chọn world đó ngay.</p>
          </div>
        </section>
        <section className="room-card room-roster">
          <header><h2>Thành viên</h2><span>{room.count}/{room.capacity}</span></header>
          <p>IP CamTunnel của từng máy trong phòng</p>
          <ul>{members.map(m => <li key={m.ip}>
            <div><strong>{m.name}{m.self && ' (bạn)'}</strong>{m.owner && <small>Chủ phòng</small>}</div>
            <code>{m.ip}</code>
          </li>)}</ul>
          <button className="cam-button" disabled={busy} onClick={() => void act(StopFriendRoom)}>{room.owner ? 'Đóng phòng cho mọi người' : 'Rời phòng'}</button>
        </section>
      </div>
    </> : <>
      <div className="room-forms">
        <form className="room-card" onSubmit={e => { e.preventDefault(); void act(() => CreateRoom(visibility === 'public', capacity, newPassword)); }}>
          <h2>Tạo phòng</h2>
          <label>Hiển thị<select value={visibility} onChange={e => setVisibility(e.target.value)}><option value="private">Riêng tư · vào bằng ID</option><option value="public">Công khai · hiện trong danh sách</option></select></label>
          <label>Số người tối đa, gồm cả bạn<input required type="number" min={2} max={16} value={capacity || ''} onChange={e => setCapacity(Number(e.target.value))}/></label>
          <label>Mật khẩu phòng mới<input type="password" autoComplete="new-password" maxLength={128} placeholder="Có thể để trống" value={newPassword} onChange={e => setNewPassword(e.target.value)}/></label>
          <button className="cam-button cam-primary" disabled={pending}>Tạo phòng</button>
        </form>
        <form className="room-card" onSubmit={e => { e.preventDefault(); void act(() => JoinRoom(id, password)); }}>
          <h2>Vào phòng</h2>
          <label>ID phòng<input required value={id} placeholder="ID do bạn bè gửi" maxLength={40} onChange={e => setID(e.target.value.trim().toUpperCase())}/></label>
          <label>Mật khẩu để vào phòng<input type="password" autoComplete="off" maxLength={128} value={password} placeholder="Nếu phòng có mật khẩu" onChange={e => setPassword(e.target.value)}/></label>
          <button className="cam-button cam-primary" disabled={pending || !id}>Vào phòng</button>
        </form>
      </div>
      {pending && <p role="status">{busy || room?.starting ? 'Đang kết nối CamTunnel…' : 'Đang kiểm tra phòng…'}</p>}
      <section className="room-card"><header><h2>Phòng công khai</h2><button className="cam-button" onClick={() => setRevision(r => r + 1)}><RefreshCw size={14}/> Làm mới</button></header>
        {listing && <p role="status">{listing}</p>}
        {!listing && !rooms.length && <p>Chưa có phòng công khai.</p>}
        <ul>{rooms.map(r => <li key={r.id}><div><strong>{r.creator}</strong><small>{r.id}</small></div><span>{r.locked && <LockKeyhole size={14} aria-label="Có mật khẩu"/>}{r.count}/{r.capacity}
          <button className="cam-button" disabled={pending || r.count >= r.capacity} onClick={() => { setID(r.id); setPassword(''); if (!r.locked) void act(() => JoinRoom(r.id, '')); else { setNotice('Nhập mật khẩu để vào phòng của ' + r.creator + '.'); document.querySelector<HTMLInputElement>('input[autocomplete="off"]')?.focus(); } }}>{r.locked ? 'Nhập mật khẩu' : 'Tham gia'}</button></span></li>)}</ul>
      </section>
    </>}
  </main>;
}
