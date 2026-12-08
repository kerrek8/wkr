import { FormEvent, useState } from 'react';

type Props = {
  onCancel: () => void;
  onDone: () => void;
  onChangePassword: (currentPassword: string, newPassword: string) => Promise<void>;
};

export function PasswordChange({ onCancel, onDone, onChangePassword }: Props) {
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmation, setConfirmation] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [changed, setChanged] = useState(false);

  async function submit(event: FormEvent) {
    event.preventDefault();
    setError('');
    const bytes = new TextEncoder().encode(newPassword).length;
    if (bytes < 12 || bytes > 72) {
      setError('Новый пароль должен содержать от 12 до 72 байт в UTF-8.');
      return;
    }
    if (newPassword !== confirmation) {
      setError('Новый пароль и подтверждение не совпадают.');
      return;
    }
    setBusy(true);
    try {
      await onChangePassword(currentPassword, newPassword);
      setCurrentPassword('');
      setNewPassword('');
      setConfirmation('');
      setChanged(true);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  if (changed) return <main className="center"><section className="panel login" aria-live="polite"><h1>Пароль изменён</h1><p>Все сеансы завершены. Войдите с новым паролем.</p><button onClick={onDone}>Перейти ко входу</button></section></main>;

  return <main className="center"><form className="panel login" onSubmit={submit}><h1>Смена пароля</h1><p>После смены пароля все сеансы завершатся.</p><label>Текущий пароль<input type="password" autoComplete="current-password" required autoFocus value={currentPassword} onChange={e => setCurrentPassword(e.target.value)} /></label><label>Новый пароль<input type="password" autoComplete="new-password" required value={newPassword} onChange={e => setNewPassword(e.target.value)} /></label><small>От 12 до 72 байт в UTF-8.</small><label>Повторите новый пароль<input type="password" autoComplete="new-password" required value={confirmation} onChange={e => setConfirmation(e.target.value)} /></label>{error && <p className="error" role="alert">{error}</p>}<button type="submit" disabled={busy}>{busy ? 'Сохранение…' : 'Изменить пароль'}</button><button type="button" className="secondary" disabled={busy} onClick={onCancel}>Отмена</button></form></main>;
}
