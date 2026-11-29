import { useEffect, useState } from 'react';
import { Copy } from 'lucide-react';
import { GetWorldPort, WorldInvites, GetFriendRoom, CreateFriendRoom, StopFriendRoom } from '../../wailsjs/go/main/App';
import { ClipboardSetText } from '../../wailsjs/runtime/runtime';
import { Dialog } from './Dialog';

interface Props {
  id: string;
  name: string;
  onClose: () => void;
  onLaunch: () => void;
  launchBusy: boolean;
}

export function HostWorld({ id, name, onClose, onLaunch, launchBusy }: Props) {
  const [port, setPort] = useState<number | null>(null);
  const [manual, setManual] = useState('');
  const [mode, setMode] = useState('room');
  const [code, setCode] = useState('');
  const [addresses, setAddresses] = useState<string[]>([]);
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let active = true;
    const poll = async () => {
      try {
        const [value, room] = await Promise.all([GetWorldPort(id), GetFriendRoom()]);
        if (active) { setPort(value); setCode(room.instanceId === id ? room.code : ''); }
      } catch (err) { if (active) setNotice(String(err)); }
    };
    void poll();
    const timer = setInterval(poll, 1500);
    return () => { active = false; clearInterval(timer); };
  }, [id]);
  const chosen = Number(manual || port);
  useEffect(() => { setAddresses([]); setNotice(''); }, [mode, chosen, port]);
  const getInvites = async () => {
    setBusy(true); setNotice(''); setAddresses([]);
    try {
      if (mode === 'room') setCode((await CreateFriendRoom(id, chosen)).code);
      else setAddresses(await WorldInvites(id, mode, chosen));
    }
    catch (err) { setNotice(String(err)); }
    finally { setBusy(false); }
  };
  return <Dialog busy={busy} titleId="host-title" onClose={onClose}>
    <div className="host-panel">
      <h2 id="host-title">Host thế giới · {name}</h2>
      <p>Vào thế giới Singleplayer, nhấn Esc → Open to LAN → Start LAN World. Giữ thế giới mở trong lúc chơi cùng bạn bè.</p>
      <label>Kết nối
        <select value={mode} disabled={busy} onChange={e => setMode(e.target.value)}>
          <option value="lan">LAN · cùng mạng</option>
          <option value="room">CamTunnel · chơi từ xa bằng mã mời</option>
        </select>
      </label>

      {mode === 'room' && code ? <>
        <label>Mã mời<input readOnly value={code} onFocus={e => e.target.select()} /></label>
        <p>Bạn bè mở Bản cài cá nhân → Nhập mã mời. Mã dùng được tối đa 12 giờ và hết hiệu lực khi đóng thế giới hoặc dừng host.</p>
        <button className="cam-button cam-primary" onClick={() => ClipboardSetText(code).then(ok => setNotice(ok ? 'Đã sao chép mã mời.' : 'Chưa sao chép được mã.')).catch(e => setNotice(String(e)))}><Copy size={16}/> Sao chép mã mời</button>
        <button className="cam-button" onClick={async () => { try { await StopFriendRoom(); setCode(''); setNotice('Đã đóng phòng.'); } catch (e) { setNotice(String(e)); } }}>Dừng host</button>
      </> : port === -1 ? <button className="cam-button cam-primary" disabled={launchBusy} onClick={onLaunch}>Mở Minecraft để host</button> :
        <><label>Cổng Open to LAN
          <input type="number" min={1} max={65535} disabled={busy} value={manual || (port && port > 0 ? port : '')}
            placeholder="Nhập cổng trong chat Minecraft" onChange={e => setManual(e.target.value)} />
        </label>
        <button className="cam-button cam-primary" disabled={busy || port === null || !Number.isInteger(chosen) || chosen < 1 || chosen > 65535} onClick={getInvites}>
          {busy ? 'Đang kết nối…' : mode === 'room' ? 'Tạo mã mời' : 'Lấy địa chỉ mời bạn'}
        </button></>}
      {port !== null && port >= 0 && addresses.length > 0 && <>
        <p>Bạn bè mở cùng modpack, vào Multiplayer → Direct Connection rồi dán địa chỉ.</p>
        {addresses.map(addr => <button className="cam-button" key={addr} onClick={async () => {
          try { setNotice(await ClipboardSetText(addr) ? 'Đã sao chép địa chỉ.' : 'Chưa sao chép được địa chỉ.'); }
          catch (err) { setNotice(String(err)); }
        }}><Copy size={16}/>{addr}</button>)}
      </>}
      {notice && <p role="status">{notice}</p>}
      <button className="cam-button" disabled={busy} onClick={onClose}>Đóng</button>
    </div>
  </Dialog>;
}
