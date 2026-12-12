import { useEffect, useState } from 'react';

type Field = { name: string; type: string; required: boolean };
type Table = { label: string; fields: Field[] };
type Item = { id: number; is_active: boolean; [key: string]: unknown };
type API = <T>(url: string, init?: RequestInit) => Promise<T>;

const labels: Record<string, string> = {
  code: 'Код', name: 'Название', description: 'Описание', organization_id: 'ID организации',
  basin_id: 'ID бассейна', zone_id: 'ID зоны', district: 'Район', common_name: 'Русское название',
  latin_name: 'Латинское название', ecological_group: 'Экологическая группа',
  category: 'Категория', unit_id: 'ID единицы измерения', value_kind: 'Тип значения',
  group_name: 'Группа', reference_document: 'Документ-источник', short_name: 'Краткое название',
  address: 'Адрес', symbol: 'Обозначение',
};

export function ReferenceAdmin({ api, onClose, onChanged, canManage }: { api: API; onClose: () => void; onChanged: () => void; canManage: boolean }) {
  const [tables, setTables] = useState<Record<string, Table>>({});
  const [tableKey, setTableKey] = useState('');
  const [items, setItems] = useState<Item[]>([]);
  const [values, setValues] = useState<Record<string, string>>({});
  const [editingID, setEditingID] = useState<number | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  async function loadItems(key: string) {
    if (!key) return;
    try { setItems((await api<{ items: Item[] }>(`/admin/references/${key}`)).items); setError(''); }
    catch (e) { setError((e as Error).message); }
  }
  useEffect(() => {
    async function loadTables() {
      try {
        const definitions = (await api<{ tables: Record<string, Table> }>('/admin/references')).tables;
        setTables(definitions);
        const first = Object.keys(definitions)[0] || '';
        setTableKey(first);
        await loadItems(first);
      } catch (e) { setError((e as Error).message); }
    }
    void loadTables();
  }, []);

  const table = tables[tableKey];
  function edit(item: Item) {
    setEditingID(item.id);
    setValues(Object.fromEntries(table.fields.map(field => [field.name, item[field.name] == null ? '' : String(item[field.name])] )));
  }
  function clearForm() { setEditingID(null); setValues({}); }
  function payload() {
    return Object.fromEntries(table.fields.map(field => {
      const value = values[field.name] ?? '';
      if (field.type === 'integer') return [field.name, value === '' && !field.required ? null : Number(value)];
      if (field.type.startsWith('enum:')) return [field.name, value];
      return [field.name, value === '' && !field.required ? null : value];
    }));
  }
  async function save(event: { preventDefault: () => void }) {
    event.preventDefault(); if (!table) return;
    setBusy(true); setError('');
    try {
      const method = editingID === null ? 'POST' : 'PATCH';
      const suffix = editingID === null ? '' : `/${editingID}`;
      await api(`/admin/references/${tableKey}${suffix}`, { method, body: JSON.stringify(payload()) });
      clearForm(); await loadItems(tableKey);
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  }
  async function deactivate(item: Item) {
    if (!window.confirm(`Отключить запись справочника №${item.id}?`)) return;
    setError('');
    try { await api(`/admin/references/${tableKey}/${item.id}/deactivate`, { method: 'POST', body: JSON.stringify({}) }); await loadItems(tableKey); }
    catch (e) { setError((e as Error).message); }
  }
  async function activate(item: Item) {
    setBusy(true); setError('');
    try { await api(`/admin/references/${tableKey}/${item.id}`, { method: 'PATCH', body: JSON.stringify({ is_active: true }) }); await loadItems(tableKey); }
    catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  }
  function close() { onChanged(); onClose(); }

  return <div className="overlay"><section className="panel dialog"><div className="dialog-head"><h2>Справочники</h2><button className="link" onClick={close}>Закрыть</button></div>
    <label>Справочник<select value={tableKey} onChange={async event => { const key = event.target.value; setTableKey(key); clearForm(); await loadItems(key); }}>{Object.entries(tables).map(([key, item]) => <option key={key} value={key}>{item.label}</option>)}</select></label>
    {table && <>{(canManage || editingID !== null) && <form className="form-grid" onSubmit={save}><h3>{editingID === null ? 'Новая запись' : `Изменение записи №${editingID}`}</h3>{table.fields.map(field => <label key={field.name}>{labels[field.name] || field.name}{field.type.startsWith('enum:') ? <select required={field.required} value={values[field.name] || ''} onChange={event => setValues({ ...values, [field.name]: event.target.value })}><option value="">Выберите значение</option>{field.type.slice(5).split(',').map(option => <option key={option} value={option}>{option}</option>)}</select> : <input type={field.type === 'integer' ? 'number' : 'text'} min={field.type === 'integer' ? 1 : undefined} required={field.required} value={values[field.name] || ''} onChange={event => setValues({ ...values, [field.name]: event.target.value })} />}</label>)}<div className="dialog-actions"><button disabled={busy}>{busy ? 'Сохраняю…' : editingID === null ? 'Добавить' : 'Сохранить'}</button>{editingID !== null && <button type="button" className="secondary" onClick={clearForm}>Отмена</button>}</div></form>}
    <h3>Записи</h3><div className="table-wrap"><table><thead><tr>{table.fields.map(field => <th key={field.name}>{labels[field.name] || field.name}</th>)}<th>Состояние</th><th>Действия</th></tr></thead><tbody>{items.map(item => <tr key={item.id}><td>{item.id}</td>{table.fields.map(field => <td key={field.name}>{item[field.name] == null ? '—' : String(item[field.name])}</td>)}<td>{item.is_active ? 'Активна' : 'Неактивна'}</td><td><button className="link" onClick={() => edit(item)}>Изменить</button>{canManage && item.is_active && <button className="link" onClick={() => deactivate(item)}>Отключить</button>}{canManage && !item.is_active && <button className="link" disabled={busy} onClick={() => activate(item)}>Активировать</button>}</td></tr>)}{items.length === 0 && <tr><td className="empty" colSpan={table.fields.length + 3}>Записей нет</td></tr>}</tbody></table></div></>}
    {error && <p className="error" role="alert">{error}</p>}
  </section></div>;
}
