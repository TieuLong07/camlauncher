import { useEffect, useState } from 'react';
import { Copy, LockKeyhole, RefreshCw, Users } from 'lucide-react';
import { CreateRoom, GetFriendRoom, JoinRoom, ListRooms, StopFriendRoom } from '../../wailsjs/go/main/App';
import { ClipboardSetText } from '../../wailsjs/runtime/runtime';

type Status = Awaited<ReturnType<typeof GetFriendRoom>>;
type Directory = Awaited<ReturnType<typeof ListRooms>>;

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
  return <main className="rooms-view">
    <header className="instance-header"><div><h1>CamTunnel</h1>
      <p>LAN cho Minecraft Java · Vào phòng trước, mở game khi sẵn sàng.</p></div></header>
    {(notice || room?.notice) && <p role="status" className="launcher-notice">{notice || room?.notice}</p>}
    {room?.id ? <section className="room-card">
      <header><h2>Phòng của {room.creator}</h2><span>{room.public ? 'Công khai' : 'Riêng tư'}{room.locked ? ' · Có mật khẩu' : ''}</span></header>
      <label>ID phòng<div className="room-invite"><input readOnly value={room.id} onFocus={e => e.target.select()}/>
        <button className="cam-button" onClick={() => ClipboardSetText(room.id).then(ok => setNotice(ok ? 'Đã sao chép ID phòng.' : 'Hãy chọn và sao chép ID phòng.')).catch(e => setNotice(String(e)))}><Copy size={15}/> Sao chép</button></div></label>
      <h3>Thành viên · {room.count}/{room.capacity}</h3>
      <ul>{room.members?.map((m, i) => <li key={i}><span><Users size={15}/> {m.name}{m.self ? ' (bạn)' : ''}</span><small>{m.world ? 'Đang mở world' : 'Trong phòng'}</small></li>)}</ul>
      <p>Bất kỳ thành viên nào cũng có thể mở world bằng Open to LAN. Những người còn lại mở Minecraft cùng phiên bản và modpack, vào Multiplayer rồi chọn “CamTunnel · tên người chơi”.</p>
      <button className="cam-button" disabled={busy} onClick={() => void act(StopFriendRoom)}>{room.owner ? 'Đóng phòng cho mọi người' : 'Rời phòng'}</button>
    </section> : <>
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
