import { useEffect, useMemo, useRef, useState } from 'react';

type Field = { name: string; type: string; required: boolean };
type Table = { label: string; fields: Field[] };
type Item = { id: number; is_active: boolean; [key: string]: unknown };
type API = <T>(url: string, init?: RequestInit) => Promise<T>;
type Choice = { id: number; name: string; code?: string; is_active?: boolean; basin_id?: number };
type Props = { api: API; tableKey: string; onTableChange: (key: string) => void; onClose: () => void; onChanged: () => void; canManage: boolean };

const labels: Record<string, string> = {
  code: 'Код', name: 'Название', description: 'Описание', organization_id: 'Организация',
  basin_id: 'Бассейн', zone_id: 'Зона', district: 'Район', common_name: 'Русское название',
  latin_name: 'Латинское название', ecological_group: 'Экологическая группа', category: 'Категория',
  unit_id: 'Единица измерения', value_kind: 'Тип значения', group_name: 'Группа',
  reference_document: 'Документ-источник', short_name: 'Краткое название', address: 'Адрес', symbol: 'Обозначение',
};
const relationTables: Record<string, string> = { organization_id: 'organizations', basin_id: 'water_basins', zone_id: 'zones', unit_id: 'units' };
const relationCache: Record<string, Choice[]> = {};

export function ReferenceAdmin({ api, tableKey, onTableChange, onClose, onChanged, canManage }: Props) {
  const [tables, setTables] = useState<Record<string, Table>>({});
  const [items, setItems] = useState<Item[]>([]);
  const [values, setValues] = useState<Record<string, string>>({});
  const [editingID, setEditingID] = useState<number | null>(null);
  const [formOpen, setFormOpen] = useState(false);
  const [selectedID, setSelectedID] = useState<number | null>(null);
  const [search, setSearch] = useState('');
  const [activeFilter, setActiveFilter] = useState<'all' | 'active' | 'inactive'>('all');
  const [error, setError] = useState('');
  const [loadingTables, setLoadingTables] = useState(true);
  const [loadingItems, setLoadingItems] = useState(false);
  const [busy, setBusy] = useState(false);
  const [relations, setRelations] = useState<Record<string, Choice[]>>({});
  const formRef = useRef<HTMLFormElement>(null);
  const selectedRowRef = useRef<HTMLTableRowElement>(null);
  const itemsRequest = useRef(0);

  const table = tables[tableKey];
  const relationNames = table?.fields.flatMap(field => relationTables[field.name] ? [field.name] : []) || [];
  const relationSignature = relationNames.join('|');

  async function loadItems(key: string) {
    const request = ++itemsRequest.current;
    if (!key) { setItems([]); return; }
    setLoadingItems(true); setError(''); setItems([]);
    try {
      const result = await api<{ items: Item[] }>(`/admin/references/${key}`);
      if (request === itemsRequest.current) setItems(result.items);
    } catch (e) { if (request === itemsRequest.current) setError((e as Error).message); }
    finally { if (request === itemsRequest.current) setLoadingItems(false); }
  }
  useEffect(() => {
    let mounted = true;
    void api<{ tables: Record<string, Table> }>('/admin/references').then(({ tables: definitions }) => {
      if (!mounted) return;
      setTables(definitions);
      const key = tableKey in definitions ? tableKey : 'fish_species' in definitions ? 'fish_species' : Object.keys(definitions)[0] || '';
      if (key !== tableKey) onTableChange(key);
      if (key) void loadItems(key);
    }).catch(e => { if (mounted) setError((e as Error).message); }).finally(() => { if (mounted) setLoadingTables(false); });
    return () => { mounted = false; };
  }, []);
  useEffect(() => {
    if (!table || !relationNames.length) { setRelations({}); return; }
    let mounted = true;
    void Promise.all(relationNames.map(async fieldName => {
      const key = relationTables[fieldName];
      if (!relationCache[key]) relationCache[key] = (await api<{ items: Choice[] }>(`/admin/references/${key}`)).items;
      return [fieldName, relationCache[key]] as const;
    })).then(entries => { if (mounted) setRelations(Object.fromEntries(entries)); }).catch(e => { if (mounted) setError((e as Error).message); });
    return () => { mounted = false; };
  }, [tableKey, relationSignature]);

  const filteredItems = useMemo(() => items.filter(item => {
    if (activeFilter === 'active' && !item.is_active) return false;
    if (activeFilter === 'inactive' && item.is_active) return false;
    if (!search.trim()) return true;
    const needle = search.trim().toLocaleLowerCase('ru');
    return (table?.fields || []).some(field => {
      const value = String(displayValue(item, field));
      return value !== '—' && value.toLocaleLowerCase('ru').includes(needle);
    });
  }), [items, activeFilter, search, table, tableKey]);

  function edit(item: Item) {
    setSelectedID(item.id); setEditingID(item.id); setFormOpen(true);
    setValues(Object.fromEntries((table?.fields || []).map(field => [field.name, item[field.name] == null ? '' : String(item[field.name])] )));
    requestAnimationFrame(() => formRef.current?.querySelector<HTMLElement>('input, select')?.focus());
  }
  function clearForm() { setEditingID(null); setFormOpen(false); setValues({}); requestAnimationFrame(() => selectedRowRef.current?.focus()); }
  function newItem() { setSelectedID(null); setEditingID(null); setFormOpen(true); setValues({}); requestAnimationFrame(() => formRef.current?.querySelector<HTMLElement>('input, select')?.focus()); }
  function payload() {
    return Object.fromEntries((table?.fields || []).map(field => {
      const value = values[field.name] ?? '';
      if (field.type === 'integer') return [field.name, value === '' && !field.required ? null : Number(value)];
      if (field.type.startsWith('enum:')) return [field.name, value];
      return [field.name, value === '' && !field.required ? null : value];
    }));
  }
  async function save(event: { preventDefault: () => void }) {
    event.preventDefault(); if (!table || busy) return;
    setBusy(true); setError('');
    try {
      const method = editingID === null ? 'POST' : 'PATCH';
      const suffix = editingID === null ? '' : `/${editingID}`;
      const saved = await api<Item>(`/admin/references/${tableKey}${suffix}`, { method, body: JSON.stringify(payload()) });
      setSelectedID(saved?.id ?? editingID); setEditingID(null); setValues({}); await loadItems(tableKey); onChanged();
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  }
  async function deactivate(item: Item) {
    if (!canManage || busy || !window.confirm(`Отключить запись справочника №${item.id}?`)) return;
    setBusy(true); setError('');
    try { await api(`/admin/references/${tableKey}/${item.id}/deactivate`, { method: 'POST', body: JSON.stringify({}) }); await loadItems(tableKey); onChanged(); }
    catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  }
  async function activate(item: Item) {
    if (!canManage || busy) return;
    setBusy(true); setError('');
    try { await api(`/admin/references/${tableKey}/${item.id}`, { method: 'PATCH', body: JSON.stringify({ is_active: true }) }); await loadItems(tableKey); onChanged(); }
    catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  }
  function changeTable(key: string) {
    setSearch(''); setActiveFilter('all'); setSelectedID(null); setEditingID(null); setFormOpen(false); setValues({}); setItems([]); setError(''); onTableChange(key); void loadItems(key);
  }
  function renderField(field: Field) {
    const label = labels[field.name] || field.name;
    const relationKey = relationTables[field.name];
    if (relationKey) {
      const options = relations[field.name] || [];
      const value = values[field.name] || '';
      const current = options.find(option => String(option.id) === value);
      const available = field.name === 'zone_id' && values.basin_id ? options.filter(option => option.basin_id === Number(values.basin_id)) : options;
      const includeCurrent = current && !current.is_active && !available.some(option => String(option.id) === value);
      return <label key={field.name}>{label}<select required={field.required} value={value} onChange={event => {
        const next = { ...values, [field.name]: event.target.value };
        if (field.name === 'basin_id' && next.zone_id) {
          const zone = options.find(option => String(option.id) === next.zone_id);
          if (zone && zone.basin_id !== Number(event.target.value)) next.zone_id = '';
        }
        setValues(next);
      }}>
        {!field.required && <option value="">Не указано</option>}
        {includeCurrent && <option value={value}>{current.name} (неактивна, текущая связь)</option>}
        {available.map(option => <option key={option.id} value={option.id}>{option.name}{option.code ? ` · ${option.code}` : ''}{option.is_active === false ? ' (неактивна)' : ''}</option>)}
      </select></label>;
    }
    if (field.type.startsWith('enum:')) return <label key={field.name}>{label}<select required={field.required} value={values[field.name] || ''} onChange={event => setValues({ ...values, [field.name]: event.target.value })}><option value="">Выберите значение</option>{field.type.slice(5).split(',').map(option => <option key={option} value={option}>{option}</option>)}</select></label>;
    return <label key={field.name}>{label}<input type={field.type === 'integer' ? 'number' : 'text'} min={field.type === 'integer' ? 1 : undefined} required={field.required} value={values[field.name] || ''} onChange={event => setValues({ ...values, [field.name]: event.target.value })} /></label>;
  }
  function displayValue(item: Item, field: Field): string {
    if (field.name === 'name' && tableKey === 'fish_species') return String(item.common_name ?? item.name ?? '—');
    const value = item[field.name];
    if (['zone_id', 'basin_id', 'unit_id', 'organization_id'].includes(field.name)) {
      const relation = relationTables[field.name];
      const candidate = relation && relationCache[relation]?.find(option => option.id === Number(value));
      if (candidate) return candidate.name;
    }
    return value == null ? '—' : String(value);
  }

  return <section className="reference-admin" aria-labelledby="reference-admin-title">
    <header className="reference-admin-head"><div><h1 id="reference-admin-title">Справочники</h1><p className="muted">Просмотр и редактирование записей</p></div><button className="secondary" onClick={onClose}>К реестру</button></header>
    {loadingTables ? <p className="muted">Загрузка справочников…</p> : !Object.keys(tables).length ? <p className="reference-empty">Метаданные справочников недоступны.</p> : <>
      <div className="reference-controls">
        <label>Справочник<select value={tableKey} onChange={event => changeTable(event.target.value)}>{Object.entries(tables).map(([key, item]) => <option key={key} value={key}>{item.label}</option>)}</select></label>
        <label>Поиск<input type="search" value={search} onChange={event => setSearch(event.target.value)} placeholder="По отображаемым полям" /></label>
        <label>Состояние<select value={activeFilter} onChange={event => setActiveFilter(event.target.value as typeof activeFilter)}><option value="all">Все</option><option value="active">Активные</option><option value="inactive">Неактивные</option></select></label>
        <span className="muted reference-count">Записей: {filteredItems.length}{filteredItems.length !== items.length ? ` из ${items.length}` : ''}</span>
        {canManage && <button type="button" onClick={newItem}>Новая запись</button>}
      </div>
      {error && <p className="error reference-error" role="alert">{error}</p>}
      <div className="reference-layout">
        <section className="reference-list" aria-label="Записи справочника">
          {loadingItems ? <p className="reference-empty">Загрузка записей…</p> : items.length === 0 ? <p className="reference-empty">В справочнике пока нет записей.</p> : filteredItems.length === 0 ? <p className="reference-empty">Совпадений нет.</p> : <div className="table-wrap"><table><thead><tr><th>ID</th>{table?.fields.map(field => <th key={field.name}>{field.name === 'name' && tableKey === 'fish_species' ? labels.common_name : labels[field.name] || field.name}</th>)}<th>Состояние</th>{canManage && <th>Действия</th>}</tr></thead><tbody>{filteredItems.map(item => <tr key={item.id} tabIndex={0} aria-selected={selectedID === item.id} ref={selectedID === item.id ? selectedRowRef : null} onClick={() => setSelectedID(item.id)} onKeyDown={event => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); setSelectedID(item.id); } }}><td>{item.id}</td>{table?.fields.map(field => <td key={field.name}>{displayValue(item, field)}</td>)}<td className="reference-status">{item.is_active ? 'Активна' : 'Неактивна'}</td>{canManage && <td><div className="reference-actions"><button type="button" className="link" onClick={event => { event.stopPropagation(); edit(item); }}>Изменить</button>{item.is_active && <button type="button" className="link" disabled={busy} onClick={event => { event.stopPropagation(); void deactivate(item); }}>Отключить</button>}{!item.is_active && <button type="button" className="link" disabled={busy} onClick={event => { event.stopPropagation(); void activate(item); }}>Активировать</button>}</div></td>}</tr>)}</tbody></table></div>}
        </section>
        <aside className="panel reference-form"><h2>{formOpen ? editingID === null ? 'Новая запись' : `Изменение записи №${editingID}` : selectedID ? `Запись №${selectedID}` : 'Выберите запись'}</h2>
          {formOpen && canManage ? <form ref={formRef} className="form-grid" onSubmit={save}>{table?.fields.map(renderField)}<div className="dialog-actions"><button disabled={busy}>{busy ? 'Сохраняю…' : 'Сохранить'}</button><button type="button" className="secondary" disabled={busy} onClick={clearForm}>Отменить</button></div></form> : selectedID == null ? <p className="muted">Выберите строку в таблице.{canManage ? ' Или создайте новую запись.' : ''}</p> : <><p className="muted">{canManage ? 'Для изменения выберите «Изменить» в строке.' : 'Просмотр записи.'}</p>{canManage && <button type="button" onClick={() => { const item = items.find(row => row.id === selectedID); if (item) edit(item); }}>Изменить</button>}</>}
        </aside>
      </div>
    </>}
  </section>;
}
