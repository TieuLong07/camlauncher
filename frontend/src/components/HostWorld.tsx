import { useEffect, useState } from 'react';
import { Copy } from 'lucide-react';
import { GetWorldPort, WorldInvites } from '../../wailsjs/go/main/App';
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
  const [addresses, setAddresses] = useState<string[]>([]);
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let active = true;
    const poll = async () => {
      try {
        const value = await GetWorldPort(id);
        if (active) setPort(value);
      } catch (err) { if (active) setNotice(String(err)); }
    };
    void poll();
    const timer = setInterval(poll, 1500);
    return () => { active = false; clearInterval(timer); };
  }, [id]);
  const chosen = Number(manual || port);
  useEffect(() => { setAddresses([]); setNotice(''); }, [chosen, port]);
  const getInvites = async () => {
    setBusy(true); setNotice(''); setAddresses([]);
    try {
      setAddresses(await WorldInvites(id, 'lan', chosen));
    }
    catch (err) { setNotice(String(err)); }
    finally { setBusy(false); }
  };
  return <Dialog busy={busy} titleId="host-title" onClose={onClose}>
    <div className="host-panel">
      <h2 id="host-title">Host thế giới · {name}</h2>
      <p>Vào thế giới Singleplayer, nhấn Esc → Open to LAN → Start LAN World. Giữ thế giới mở trong lúc chơi cùng bạn bè.</p>
      {port === -1 ? <button className="cam-button cam-primary" disabled={launchBusy} onClick={onLaunch}>Mở Minecraft để host</button> :
        <><label>Cổng Open to LAN
          <input type="number" min={1} max={65535} disabled={busy} value={manual || (port && port > 0 ? port : '')}
            placeholder="Nhập cổng trong chat Minecraft" onChange={e => setManual(e.target.value)} />
        </label>
        <button className="cam-button cam-primary" disabled={busy || port === null || !Number.isInteger(chosen) || chosen < 1 || chosen > 65535} onClick={getInvites}>
          {busy ? 'Đang kết nối…' : 'Lấy địa chỉ mời bạn'}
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
