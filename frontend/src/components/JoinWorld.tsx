import { useEffect, useState } from 'react';
import { GetFriendRoom, GetWorldPort, JoinFriendRoom, StopFriendRoom } from '../../wailsjs/go/main/App';
import { ClipboardSetText } from '../../wailsjs/runtime/runtime';
import { main, models } from '../../wailsjs/go/models';
import { Dialog } from './Dialog';

interface Props {
  instances: models.Instance[];
  selected: models.Instance | null;
  onSelect: (instance: models.Instance) => void;
  onLaunch: () => void;
  launchBusy: boolean;
  offline: boolean;
  onClose: () => void;
}

export function JoinWorld({ instances, selected, onSelect, onLaunch, launchBusy, offline, onClose }: Props) {
  const [code, setCode] = useState('');
  const [room, setRoom] = useState<main.FriendRoomStatus | null>(null);
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let mounted = true;
    const refresh = () => GetFriendRoom().then(r => { if (mounted) setRoom(r); }).catch(e => { if (mounted) setNotice(String(e)); });
    void refresh();
    const timer = setInterval(refresh, 1500);
    return () => { mounted = false; clearInterval(timer); };
  }, []);
  const join = async () => {
    if (!selected) return;
    setBusy(true); setNotice('');
    try {
      setRoom(await JoinFriendRoom(selected.id, code.trim()));
      setCode('');
      if (!launchBusy && await GetWorldPort(selected.id) < 0) { onClose(); onLaunch(); }
    } catch (err) { setNotice(String(err)); }
    finally { setBusy(false); }
  };
  return <Dialog titleId="join-title" onClose={onClose} busy={busy}>
    <div className="host-panel">
      <h2 id="join-title">Vào phòng CamTunnel</h2>
      {room?.mode ? <>
        <p>{room.mode === 'host' ? 'Bạn đang host một thế giới.' : 'Đã kết nối với phòng của bạn bè.'}</p>
        {room.address && <>
          <p>Trong Minecraft, mở Multiplayer và chọn phòng LAN có tên CamTunnel.</p>
          {!offline && <p>Bạn cũng có thể dùng địa chỉ này trong Direct Connection.</p>}
          {!offline && <button className="cam-button" onClick={() => ClipboardSetText(room.address).then(ok => setNotice(ok ? 'Đã sao chép địa chỉ.' : 'Chưa sao chép được.')).catch(e => setNotice(String(e)))}>{room.address}</button>}
        </>}
        {room.mode === 'guest' && !launchBusy && selected?.id === room.instanceId && <button className="cam-button cam-primary" onClick={() => { onClose(); onLaunch(); }}>Mở Minecraft vào phòng</button>}
        <button className="cam-button" onClick={async () => {
          try { await StopFriendRoom(); setRoom(await GetFriendRoom()); setNotice(''); } catch(e) { setNotice(String(e)); }
        }}>{room.mode === 'host' ? 'Dừng host' : 'Rời phòng'}</button>
      </> : <>
        <label>Bản cài cùng phiên bản và modpack với host
          <select value={selected?.id || ''} disabled={busy} onChange={e => { const inst = instances.find(i => i.id === e.target.value); if (inst) onSelect(inst); }}>
            {!selected && <option value="">Chọn bản cài</option>}
            {instances.map(i => <option key={i.id} value={i.id}>{i.name} · {i.gameVersion}</option>)}
          </select>
        </label>
        <p>{offline ? 'Sau khi nhập mã, mở Multiplayer trong Minecraft và chọn phòng LAN có tên CamTunnel.' : 'CamLauncher sẽ mở Minecraft và kết nối tới thế giới của host.'}</p>
        <label>Mã mời<input autoFocus placeholder="CAM1-…" value={code} disabled={busy} onChange={e => setCode(e.target.value)} /></label>
        <button className="cam-button cam-primary" disabled={busy || !selected || !code.trim() || !room} onClick={join}>{busy ? 'Đang kết nối…' : 'Vào phòng'}</button>
      </>}
      {notice && <p role="status">{notice}</p>}
      <button className="cam-button" disabled={busy} onClick={onClose}>Đóng</button>
    </div>
  </Dialog>;
}
