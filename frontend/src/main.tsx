import { FormEvent, useEffect, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import './styles.css';
import { formatMeasurement } from './measurementValue';
import { PasswordChange } from './PasswordChange';
import { MaterialsSearch } from './MaterialsSearch';
import { ErrorNotice } from './ErrorNotice';
import { ReferenceAdmin } from './ReferenceAdmin';

type User = { id: number; full_name: string; login: string; role: string };
type Card = { id: number; card_number: string; title: string; status: string; status_name: string; research_type: string; water_body: string; updated_at: string };
type Sample = { id: number; fish_species_id: number; fish_species: string; sanitary_status_id?: number | null; examined_count: number | null; fish_age?: string | null; sample_weight_or_size?: string | null; parasites_in_muscles_absent?: boolean | null; note?: string | null; measurements?: Measurement[]; parasitology_findings?: Finding[] };
type Measurement = { id: number; indicator_id: number; indicator: string; value_qualifier: string; numeric_value?: number | null; text_value?: string | null; boolean_value?: boolean | null; uncertainty_value?: number | null; raw_display_value?: string | null };
type Finding = { id: number; parasite_id: number; parasite: string; localization_id?: number | null; infected_count?: number | null; extensity_percent?: number | null; intensity_mean?: number | null; amplitude_min?: number | null; amplitude_max?: number | null; abundance_index?: number | null; average_number?: number | null };
type CardDetails = Card & { research_type_id: number; water_body_id: number; catch_period_text?: string | null; catch_date_start?: string | null; catch_date_end?: string | null; analysis_date_start?: string | null; analysis_date_end?: string | null; conclusion?: string | null; samples: Sample[]; methods?: Array<{ id: number; method_id: number; method: string; note?: string }> };
type Option = { id: number; name: string; code?: string; category?: string; value_kind?: string };
type Dictionaries = { research_types: Option[]; water_bodies: Option[]; zones: Option[]; departments: Option[]; users: Option[]; fishing_gears: Option[]; fish_species: Option[]; indicators: Option[]; parasites: Option[]; organ_localizations: Option[]; research_methods: Option[]; sanitary_statuses: Option[] };
type ImportSummary = { created: number; validated: number; skipped: number; error: number };
type ImportSource = { field?: string; table?: number; row?: number; column?: number; paragraph?: number };
type ImportIssue = { code: string; severity: string; message: string; source?: ImportSource; candidates?: Array<Record<string, unknown>> };
type ImportPreviewSample = { fish_species?: string; fish_age?: string; examined_count?: number; sample_weight_or_size?: string; findings?: Array<{ parasite?: string; localization?: string }>; measurements?: Array<{ indicator_code?: string; raw_display_value?: string }> };
type ImportPreviewCard = { title?: string; card_number?: string; research_type?: string; water_body?: string; catch_period_text?: string; catch_date_start?: string; catch_date_end?: string; analysis_date_start?: string; analysis_date_end?: string; conclusion?: string; samples?: ImportPreviewSample[]; methods?: Array<{ name?: string }> };
type ImportResolution = { table: string; name: string; id: number; is_active: boolean };
type ImportFileReport = { id: number; file_name: string; status: string; result?: { title?: string; profile?: string; validated?: boolean; cards?: ImportPreviewCard[]; issues?: ImportIssue[]; candidates?: Array<Record<string, unknown>>; references_created?: ImportResolution[]; entity_extraction?: { status?: string; warning?: string; warnings?: string[]; entities?: unknown[] } }; errors?: Array<{ code?: string; message: string }> };
type ImportResult = { id: number; status: string; mode?: string; created?: number; validated?: number; skipped?: number; error?: number; summary?: ImportSummary; files?: ImportFileReport[] };
type MissingDocumentPrintField = { field: string; card_id?: number };
type ApiResponseError = Error & { code?: string; missing_fields?: MissingDocumentPrintField[]; status?: number };
type AppendixPrintField = 'card.year' | 'card.quarter' | 'organization.name' | 'organization.city' | 'region.name' | 'sample.zone' | 'sample.subzone' | 'sample.catch_area' | 'sample.catch_period';
type AppendixPrintFields = Record<AppendixPrintField, string>;
type GeneratedDocument = { id: number; document_number: string; download_url: string; card_ids: number[] };

const adminRole = 'admin';
const researcherRole = 'researcher';
const labManagerRole = 'lab_manager';
const inReviewStatus = 'in_review';
const registryFilterKeys = { waterBody: 'water_body_id', zone: 'zone_id', fishSpecies: 'fish_species_id', department: 'filter_department_id', executor: 'executor_id' } as const;
type RegistryFilterValues = { water_body_id: string; zone_id: string; fish_species_id: string; filter_department_id: string; executor_id: string };
type SavedRegistryFilter = { name: string; query: string };
function readRegistrySavedFilters(userID: number): SavedRegistryFilter[] {
  try {
    const raw = window.localStorage.getItem(`vniro.registry-filters.${userID}`);
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((item): item is SavedRegistryFilter => typeof item === 'object' && item !== null && 'name' in item && typeof item.name === 'string' && 'query' in item && typeof item.query === 'string');
  } catch { return []; }
}

let authorizedSessionExpired: (() => void) | null = null;
async function api<T>(url: string, init?: RequestInit): Promise<T> {
  const sessionExpiredAtRequest = authorizedSessionExpired;
  const headers = init?.body instanceof FormData ? { ...(init?.headers || {}) } : { 'Content-Type': 'application/json', ...(init?.headers || {}) };
  let response: Response;
  try { response = await fetch(`/api/v1${url}`, { credentials: 'include', ...init, headers }); }
  catch (error) {
    if (error instanceof TypeError) throw new Error('Не удалось связаться с сервером. Проверьте подключение и повторите попытку.');
    throw error;
  }
  if (!response.ok) {
    const error = await response.json().catch(() => ({ message: 'Ошибка сети' }));
    const failure = new Error(error.code === 'unsupported_text_source' ? 'Из файла не удалось извлечь текст для обработки' : error.message || error.error?.message || error.detail || 'Ошибка запроса') as ApiResponseError;
    failure.code = error.code;
    failure.status = response.status;
    failure.missing_fields = error.missing_fields;
    if (response.status === 401 && sessionExpiredAtRequest && authorizedSessionExpired === sessionExpiredAtRequest) sessionExpiredAtRequest();
    throw failure;
  }
  return response.status === 204 ? (undefined as T) : response.json();
}

function Login({ onLogin }: { onLogin: (user: User) => void }) {
  const [login, setLogin] = useState(''); const [password, setPassword] = useState(''); const [error, setError] = useState('');
  async function submit(event: FormEvent) { event.preventDefault(); setError(''); try { const result = await api<{ user: User }>('/auth/login', { method: 'POST', body: JSON.stringify({ login, password }) }); onLogin(result.user); } catch (e) { setError((e as Error).message); } }
  return <main className="center"><form className="panel login" onSubmit={submit}><p className="eyebrow">Web-MVP ВНИРО</p><h1>Вход в систему</h1><label>Логин<input value={login} onChange={e => setLogin(e.target.value)} autoComplete="username" /></label><label>Пароль<input type="password" value={password} onChange={e => setPassword(e.target.value)} autoComplete="current-password" /></label>{error && <ErrorNotice message={error} />}<button type="submit">Войти</button></form></main>;
}

function App({ user, onLogout }: { user: User; onLogout: () => void }) {
  const emptyDict: Dictionaries = { research_types: [], water_bodies: [], zones: [], departments: [], users: [], fishing_gears: [], fish_species: [], indicators: [], parasites: [], organ_localizations: [], research_methods: [], sanitary_statuses: [] };
  const [cards, setCards] = useState<Card[]>([]); const [total, setTotal] = useState(0); const [selected, setSelected] = useState<CardDetails | null>(null); const [showCreate, setShowCreate] = useState(false); const [showImport, setShowImport] = useState(false); const [showTemplates, setShowTemplates] = useState(false); const [showBackups, setShowBackups] = useState(false); const [showUsers, setShowUsers] = useState(false); const [showAudit, setShowAudit] = useState(false); const [query, setQuery] = useState(''); const [error, setError] = useState(''); const [importResult, setImportResult] = useState<ImportResult | null>(null); const [registryNotice, setRegistryNotice] = useState(''); const [dict, setDict] = useState<Dictionaries>(emptyDict); const [aiQuery, setAiQuery] = useState(''); const [aiBusy, setAiBusy] = useState(false);
  const [view, setView] = useState<'registry' | 'references' | 'materials'>(() => { const selectedView = new URLSearchParams(window.location.search).get('view'); return selectedView === 'references' || selectedView === 'materials' ? selectedView : 'registry'; });
  const [referenceTable, setReferenceTable] = useState(() => new URLSearchParams(window.location.search).get('table') || 'fish_species');
  const [showPassword, setShowPassword] = useState(false);
  const [appliedFilters, setAppliedFilters] = useState('');
  const [page, setPage] = useState(1); const [pageSize, setPageSize] = useState(20); const [loadingCards, setLoadingCards] = useState(false);
  const [summary, setSummary] = useState<Array<{ status: string; status_name: string; count: number }> | null>(null);
  const [status, setStatus] = useState(''); const [dateFrom, setDateFrom] = useState(''); const [dateTo, setDateTo] = useState(''); const requestID = useRef(0);
  const [structuredFilters, setStructuredFilters] = useState<RegistryFilterValues>({ water_body_id: '', zone_id: '', fish_species_id: '', filter_department_id: '', executor_id: '' });
  const [savedFilters, setSavedFilters] = useState(() => readRegistrySavedFilters(user.id));
  const [selectedSavedFilter, setSelectedSavedFilter] = useState('');
  const [selectedCardIDs, setSelectedCardIDs] = useState<Set<number>>(() => new Set());
  const [materialRevision, setMaterialRevision] = useState(0);
  const passwordTrigger = useRef<HTMLButtonElement | null>(null);
  const hasDialog = Boolean(selected || showCreate || showImport || showTemplates || showBackups || showUsers || showAudit);
  useEffect(() => {
    if (showPassword) return;
    const trigger = passwordTrigger.current;
    if (trigger?.isConnected) requestAnimationFrame(() => trigger.focus({ preventScroll: true }));
  }, [showPassword]);

  useEffect(() => {
    function closeTopmost(event: KeyboardEvent) {
      if (event.key !== 'Escape') return;
      if (showPassword) { setShowPassword(false); }
      else if (selected) setSelected(null);
      else if (showAudit) setShowAudit(false);
      else if (showUsers) setShowUsers(false);
      else if (showBackups) setShowBackups(false);
      else if (showTemplates) setShowTemplates(false);
      else if (showImport) setShowImport(false);
      else if (showCreate) setShowCreate(false);
      else return;
      event.preventDefault();
    }
    window.addEventListener('keydown', closeTopmost);
    return () => window.removeEventListener('keydown', closeTopmost);
  }, [selected, showAudit, showUsers, showBackups, showTemplates, showImport, showCreate, showPassword]);
  useEffect(() => {
    if (!hasDialog) return;
    const returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const getFocusable = (dialog: HTMLElement) => Array.from(dialog.querySelectorAll<HTMLElement>(
      'summary, a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
    )).filter(element => element.getClientRects().length > 0 && (element.tagName === 'SUMMARY' || !element.closest('details:not([open])')));
    const focusInitial = (dialog: HTMLElement) => {
      const initial = dialog.querySelector<HTMLElement>('[data-dialog-initial-focus]') || getFocusable(dialog)[0];
      initial?.focus({ preventScroll: true });
    };
    const frame = requestAnimationFrame(() => {
      const dialog = document.querySelector<HTMLElement>('.overlay[role="dialog"]');
      if (dialog) focusInitial(dialog);
    });
    function trapTab(event: KeyboardEvent) {
      if (event.key !== 'Tab') return;
      const dialog = document.querySelector<HTMLElement>('.overlay[role="dialog"]');
      if (!dialog) return;
      const focusable = getFocusable(dialog);
      if (focusable.length === 0) return;
      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      if (event.shiftKey && (document.activeElement === first || !dialog.contains(document.activeElement))) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && (document.activeElement === last || !dialog.contains(document.activeElement))) {
        event.preventDefault();
        first.focus();
      }
    }
    document.addEventListener('keydown', trapTab);
    return () => {
      cancelAnimationFrame(frame);
      document.removeEventListener('keydown', trapTab);
      if (returnFocus?.isConnected) requestAnimationFrame(() => returnFocus.focus({ preventScroll: true }));
    };
  }, [hasDialog]);
  const load = async (filters = appliedFilters, requestedPage = page, updateHistory = true) => { const request = ++requestID.current; setLoadingCards(true); try { const params = new URLSearchParams(filters); params.set('page', String(requestedPage)); const [result, totals] = await Promise.all([api<{ items: Card[]; total: number; page: number; page_size: number }>(`/research-cards/?${params}`), api<{ cards_by_status: Array<{ status: string; status_name: string; count: number }> }>(`/summaries?${filters}`).catch(() => null)]); if (request !== requestID.current) return; const lastPage = Math.max(1, Math.ceil(result.total / result.page_size)); if (result.page > lastPage) { if (!updateHistory) { if (lastPage === 1) params.delete('page'); else params.set('page', String(lastPage)); const search = params.toString(); window.history.replaceState(null, '', `${window.location.pathname}${search ? `?${search}` : ''}${window.location.hash}`); } await load(filters, lastPage, updateHistory); return; } setCards(result.items); setTotal(result.total); setSummary(totals?.cards_by_status ?? null); setPage(result.page); setPageSize(result.page_size); setAppliedFilters(filters); setQuery(params.get('q') || ''); setStatus(params.get('status') || ''); setDateFrom(params.get('date_from') || ''); setDateTo(params.get('date_to') || ''); if (updateHistory && new URLSearchParams(window.location.search).get('view') !== 'references') { if (result.page === 1) params.delete('page'); const current = new URLSearchParams(window.location.search); current.delete('view'); current.delete('table'); const search = params.toString(); const target = `${window.location.pathname}${search ? `?${search}` : ''}${window.location.hash}`; if (target !== `${window.location.pathname}${current.toString() ? `?${current}` : ''}${window.location.hash}`) window.history.pushState(null, '', target); } } catch (e) { if (request === requestID.current) setError((e as Error).message); } finally { if (request === requestID.current) setLoadingCards(false); } };
  useEffect(() => { const fromURL = () => { const params = new URLSearchParams(window.location.search); const selectedView = params.get('view'); const nextView = selectedView === 'references' || selectedView === 'materials' ? selectedView : 'registry'; setView(nextView); if (nextView === 'references') { setReferenceTable(params.get('table') || 'fish_species'); return; } const number = Number(params.get('page')); const requestedPage = Number.isSafeInteger(number) && number > 0 && number <= 107374182 ? number : 1; const filters = new URLSearchParams(); for (const key of ['q', 'status', 'date_from', 'date_to', 'water_body_id', 'zone_id', 'fish_species_id', 'filter_department_id', 'executor_id']) { const value = params.get(key); if (value) filters.set(key, value); } setStructuredFilters({ water_body_id: filters.get('water_body_id') || '', zone_id: filters.get('zone_id') || '', fish_species_id: filters.get('fish_species_id') || '', filter_department_id: filters.get('filter_department_id') || '', executor_id: filters.get('executor_id') || '' }); void load(filters.toString(), requestedPage, false); }; fromURL(); window.addEventListener('popstate', fromURL); api<Dictionaries>('/dictionaries').then(value => setDict({ ...emptyDict, ...value })).catch(e => setError(e.message)); return () => window.removeEventListener('popstate', fromURL); }, []);
  useEffect(() => { const expired = () => { setSelected(null); onLogout(); }; authorizedSessionExpired = expired; return () => { if (authorizedSessionExpired === expired) authorizedSessionExpired = null; }; }, [onLogout]);
  function applyFilters() { if (dateFrom && dateTo && dateFrom > dateTo) { setError('Дата начала не может быть позже даты окончания'); return; } setError(''); const filters = new URLSearchParams(); if (query.trim()) filters.set('q', query.trim()); if (status) filters.set('status', status); if (dateFrom) filters.set('date_from', dateFrom); if (dateTo) filters.set('date_to', dateTo); for (const [key, value] of Object.entries(structuredFilters)) if (value) filters.set(key, value); void load(filters.toString(), 1); }
  function setRegistryFilter(key: keyof RegistryFilterValues, value: string) { setStructuredFilters(previous => ({ ...previous, [key]: value })); }
  function persistSavedFilters(filters: SavedRegistryFilter[]) { try { window.localStorage.setItem(`vniro.registry-filters.${user.id}`, JSON.stringify(filters)); setSavedFilters(filters); setError(''); return true; } catch { setError('Не удалось сохранить фильтр в этом браузере'); return false; } }
  function saveRegistryFilter() { const name = window.prompt('Название сохранённого фильтра'); if (!name?.trim()) return; const normalizedName = name.trim(); if (persistSavedFilters([...savedFilters.filter(item => item.name !== normalizedName), { name: normalizedName, query: appliedFilters }].slice(-20))) setSelectedSavedFilter(normalizedName); }
  function applySavedRegistryFilter() { const saved = savedFilters.find(item => item.name === selectedSavedFilter); if (!saved) return; const filters = new URLSearchParams(saved.query); setError(''); setQuery(filters.get('q') || ''); setStatus(filters.get('status') || ''); setDateFrom(filters.get('date_from') || ''); setDateTo(filters.get('date_to') || ''); setStructuredFilters({ water_body_id: filters.get('water_body_id') || '', zone_id: filters.get('zone_id') || '', fish_species_id: filters.get('fish_species_id') || '', filter_department_id: filters.get('filter_department_id') || '', executor_id: filters.get('executor_id') || '' }); void load(saved.query, 1); }
  function deleteSavedRegistryFilter() { if (!selectedSavedFilter) return; if (persistSavedFilters(savedFilters.filter(item => item.name !== selectedSavedFilter))) setSelectedSavedFilter(''); }
  function applyQuickList(nextStatus = '') { const filters = new URLSearchParams(); if (nextStatus) filters.set('status', nextStatus); setError(''); setQuery(''); setStatus(nextStatus); setDateFrom(''); setDateTo(''); setStructuredFilters({ water_body_id: '', zone_id: '', fish_species_id: '', filter_department_id: '', executor_id: '' }); setSelectedSavedFilter(''); setAppliedFilters(filters.toString()); setPage(1); void load(filters.toString(), 1); }
  async function open(id: number) {
    try { setSelected(await api<CardDetails>(`/research-cards/${id}/`)); }
    catch (reason) { setError((reason as Error).message); }
  }
  async function action(path: string, body?: object) { await api(path, { method: 'POST', body: JSON.stringify(body || {}) }); await load(appliedFilters, page, view === 'registry'); if (selected) setSelected(await api<CardDetails>(`/research-cards/${selected.id}/`)); setMaterialRevision(revision => revision + 1); }
  async function refreshSelected() { if (!selected) return; setSelected(await api<CardDetails>(`/research-cards/${selected.id}/`)); setMaterialRevision(revision => revision + 1); }
  function closeSelected() { setSelected(null); }
  function toggleCardSelection(id: number, checked: boolean) {
    if (checked && !selectedCardIDs.has(id) && selectedCardIDs.size >= 50) {
      setError('Для приложения А можно выбрать не более 50 карточек');
      return;
    }
    const next = new Set(selectedCardIDs);
    if (checked) next.add(id); else next.delete(id);
    setSelectedCardIDs(next);
    setError('');
  }
  function togglePageSelection() {
    const pageIDs = cards.map(card => card.id);
    const pageIsSelected = pageIDs.length > 0 && pageIDs.every(id => selectedCardIDs.has(id));
    const next = new Set(selectedCardIDs);
    if (pageIsSelected) {
      pageIDs.forEach(id => next.delete(id));
    } else {
      const additions = pageIDs.filter(id => !next.has(id));
      if (next.size + additions.length > 50) {
        setError('Для приложения А можно выбрать не более 50 карточек');
        return;
      }
      pageIDs.forEach(id => next.add(id));
    }
    setSelectedCardIDs(next);
    setError('');
  }
  async function aiSearch(event: FormEvent) {
    event.preventDefault();
    if (!aiQuery.trim()) return;
    setAiBusy(true);
    try {
      const result = await api<{ filters: { q?: string; status?: string; date_from?: string; date_to?: string } }>('/ai/nl-search', { method: 'POST', body: JSON.stringify({ query: aiQuery }) });
      const filters = new URLSearchParams(Object.entries(result.filters || {}).filter(([, value]) => value != null) as Array<[string, string]>);
      setStructuredFilters({ water_body_id: '', zone_id: '', fish_species_id: '', filter_department_id: '', executor_id: '' });
      await load(filters.toString(), 1);
    } catch (e) { setError((e as Error).message); }
    finally { setAiBusy(false); }
  }
  function openView(nextView: 'references' | 'materials') { const params = new URLSearchParams(window.location.search); params.set('view', nextView); if (nextView === 'references' && !params.has('table')) params.set('table', 'fish_species'); if (nextView === 'materials') params.delete('table'); window.history.pushState(null, '', `${window.location.pathname}?${params}${window.location.hash}`); if (nextView === 'references') setReferenceTable(params.get('table') || 'fish_species'); setView(nextView); }
  function closeView() { const params = new URLSearchParams(window.location.search); params.delete('view'); params.delete('table'); window.history.pushState(null, '', `${window.location.pathname}${params.toString() ? `?${params}` : ''}${window.location.hash}`); setView('registry'); }
  async function logout() { await fetch('/api/v1/auth/logout', { method: 'POST', credentials: 'include' }); onLogout(); }
  if (showPassword) return <PasswordChange onCancel={() => setShowPassword(false)} onDone={onLogout} onChangePassword={async (currentPassword, newPassword) => { await api('/auth/password', { method: 'POST', body: JSON.stringify({ current_password: currentPassword, new_password: newPassword }) }); }} />;
  if (view === 'references') return <div className="app"><header className="topbar"><div><img src="/favicon.svg" width="36" height="36" alt="" style={{ verticalAlign: "middle", marginRight: 8 }} /><strong>ВНИРО</strong><span>Карточки НИР</span></div><div className="user">{user.full_name}<span className="role">{user.role}</span><button className="link" onClick={event => { passwordTrigger.current = event.currentTarget; setShowPassword(true); }}>Сменить пароль</button><button className="link" onClick={logout}>Выйти</button></div></header><main className="content"><ReferenceAdmin api={api} tableKey={referenceTable} onTableChange={key => { setReferenceTable(key); const params = new URLSearchParams(window.location.search); params.set('view', 'references'); params.set('table', key); window.history.pushState(null, '', `${window.location.pathname}?${params}${window.location.hash}`); }} onClose={closeView} onChanged={() => { void api<Dictionaries>('/dictionaries').then(value => setDict({ ...emptyDict, ...value })).catch(e => setRegistryNotice(`Не удалось обновить справочники реестра: ${e.message}`)); }} canManage={user.role === 'admin'} /></main></div>;
  if (view === 'materials') return <div className="app"><header className="topbar"><div><img src="/favicon.svg" width="36" height="36" alt="" style={{ verticalAlign: "middle", marginRight: 8 }} /><strong>ВНИРО</strong><span>Карточки НИР</span></div><div className="user">{user.full_name}<span className="role">{user.role}</span><button className="link" onClick={event => { passwordTrigger.current = event.currentTarget; setShowPassword(true); }}>Сменить пароль</button><button className="link" onClick={logout}>Выйти</button></div></header><main className="content"><MaterialsSearch key={user.id} api={api} onOpenCard={open} onClose={closeView} revision={materialRevision} /></main>{selected && <CardDialog card={selected} user={user} onClose={closeSelected} onAction={action} onRefresh={refreshSelected} dict={dict} />}</div>;
  return (
    <div className="app">
      <header className="topbar">
        <div><img src="/favicon.svg" width="36" height="36" alt="" style={{ verticalAlign: "middle", marginRight: 8 }} /><strong>ВНИРО</strong><span>Карточки НИР</span></div>
        <div className="user">{user.full_name}<span className="role">{user.role}</span><button className="link" onClick={event => { passwordTrigger.current = event.currentTarget; setShowPassword(true); }}>Сменить пароль</button><button className="link" onClick={logout}>Выйти</button></div>
      </header>
      <main className="content">
        <section className="toolbar">
          <div><h1>Научно-исследовательские работы</h1><p className="muted">Записей: {total}</p></div>
          <div className="actions">
            {(user.role === 'admin' || user.role === 'lab_manager') && <>{user.role === 'admin' && <button className="secondary" onClick={() => setShowAudit(true)}>Журнал действий</button>}<button className="secondary" onClick={() => setShowTemplates(true)}>Шаблоны</button></>}
            {user.role === 'admin' && <button className="secondary" onClick={() => setShowBackups(true)}>Резервные копии</button>}
            <><button className="secondary" onClick={() => openView('references')}>Справочники</button><button className="secondary" onClick={() => openView('materials')}>Поиск по материалам</button></>
            {user.role === 'admin' && <button className="secondary" onClick={() => setShowUsers(true)}>Пользователи</button>}
            <button className="secondary" onClick={() => { setImportResult(null); setRegistryNotice(''); setShowImport(true); }}>Импорт DOCX</button>
            <button className="primary-action" onClick={() => setShowCreate(true)}>Новая карточка</button>
          </div>
        </section>
        {importResult && <ImportOutcome result={importResult} />}
        {error && <ErrorNotice message={error} className="banner" />}
        <section className="panel">
          <div className="search">
            <input placeholder="Номер, название, место, вид, заключение или примечание пробы" value={query} onChange={e => setQuery(e.target.value)} onKeyDown={e => e.key === 'Enter' && !loadingCards && applyFilters()} />
            <button className="secondary" disabled={loadingCards} onClick={applyFilters}>Найти</button>
          </div>
          <div className="filters">
            <label>Статус<select value={status} onChange={e => setStatus(e.target.value)}><option value="">Все статусы</option><option value="draft">Черновик</option><option value="in_review">На проверке</option><option value="approved">Утверждено</option><option value="archived">Архив</option></select></label>
            <label>Начало отбора с<input type="date" value={dateFrom} onChange={e => setDateFrom(e.target.value)} /></label>
            <label>Начало отбора по<input type="date" value={dateTo} onChange={e => setDateTo(e.target.value)} /></label>
            <label>Водоём<select value={structuredFilters.water_body_id} onChange={e => setRegistryFilter(registryFilterKeys.waterBody, e.target.value)}><option value="">Все водоёмы</option>{dict.water_bodies.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></label>
            <label>Зона<select value={structuredFilters.zone_id} onChange={e => setRegistryFilter(registryFilterKeys.zone, e.target.value)}><option value="">Все зоны</option>{dict.zones.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></label>
            <label>Вид рыбы<select value={structuredFilters.fish_species_id} onChange={e => setRegistryFilter(registryFilterKeys.fishSpecies, e.target.value)}><option value="">Все виды</option>{dict.fish_species.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></label>
            {user.role === adminRole && <label>Подразделение<select value={structuredFilters.filter_department_id} onChange={e => setRegistryFilter(registryFilterKeys.department, e.target.value)}><option value="">Все подразделения</option>{dict.departments.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></label>}
            <label>Исполнитель<select value={structuredFilters.executor_id} onChange={e => setRegistryFilter(registryFilterKeys.executor, e.target.value)}><option value="">Все исполнители</option>{dict.users.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></label>
          </div>
          <>
            <div className="filters">
              <label>Сохранённые наборы<select value={selectedSavedFilter} onChange={event => setSelectedSavedFilter(event.target.value)}><option value="">Не выбрано</option>{savedFilters.map(item => <option key={item.name} value={item.name}>{item.name}</option>)}</select></label>
              <div className="actions">
                <button type="button" className="secondary" onClick={saveRegistryFilter}>Сохранить текущие</button>
                <button type="button" className="secondary" disabled={!selectedSavedFilter} onClick={applySavedRegistryFilter}>Применить</button>
                <button type="button" className="link" disabled={!selectedSavedFilter} onClick={deleteSavedRegistryFilter}>Удалить</button>
                {user.role === researcherRole && <button type="button" className="secondary" onClick={() => applyQuickList()}>Мои исследования</button>}
                {user.role === labManagerRole && <button type="button" className="secondary" onClick={() => applyQuickList(inReviewStatus)}>На проверке у меня</button>}
              </div>
            </div>
            <details className="advanced-ai-search">
              <summary>AI-поиск</summary>
              <form className="ai-search" onSubmit={aiSearch}>
                <input placeholder="AI-поиск: например, утверждённые работы по щуке" value={aiQuery} onChange={e => setAiQuery(e.target.value)} />
                <button className="secondary" disabled={aiBusy || loadingCards}>{aiBusy ? 'Ищу…' : 'AI-поиск'}</button>
              </form>
            </details>
          </>
          <section className="summary" aria-label="Сводка по статусам">
            <strong>Сводка по статусам</strong>
            {summary === null ? <span>{loadingCards ? 'Загрузка…' : 'Сводка недоступна'}</span> : summary.length === 0 ? <span>Нет записей</span> : <dl>{summary.map(item => <div key={item.status}><dt>{item.status_name}</dt><dd><span>{item.count}</span><meter aria-label={`Доля статуса ${item.status_name}`} min={0} max={Math.max(...summary.map(entry => entry.count), 1)} value={item.count} /></dd></div>)}</dl>}
          </section>
          {selectedCardIDs.size > 0 && <DocumentBatchPanel cardIDs={[...selectedCardIDs]} onClear={() => setSelectedCardIDs(new Set())} />}
          <RegistryTable cards={cards} selectedCardIDs={selectedCardIDs} onToggleCard={toggleCardSelection} onTogglePage={togglePageSelection} onOpen={open} />
          <nav className="pagination" aria-label="Страницы реестра">
            <button className="secondary" disabled={loadingCards || page <= 1} onClick={() => load(appliedFilters, page - 1)}>Назад</button>
            <span>Страница {page} из {Math.max(1, Math.ceil(total / pageSize))}</span>
            <button className="secondary" disabled={loadingCards || page * pageSize >= total} onClick={() => load(appliedFilters, page + 1)}>Вперёд</button>
          </nav>
        </section>
      </main>
      {showCreate && <CreateForm dict={dict} onClose={() => setShowCreate(false)} onCreated={async id => { setShowCreate(false); await load(); await open(id); }} />}
      {showImport && <ImportDialog isAdmin={user.role === adminRole} onClose={() => setShowImport(false)} onDone={async result => { setShowImport(false); setImportResult(result); setError(''); if ((result.created || 0) > 0) { await load(); try { const updated = await api<Dictionaries>('/dictionaries'); setDict({ ...emptyDict, ...updated }); setRegistryNotice(''); } catch (e) { setRegistryNotice(`Импорт записан, но справочники реестра не обновлены: ${(e as Error).message}`); } } }} />}
      {showTemplates && <TemplatesDialog user={user} onClose={() => setShowTemplates(false)} />}
      {showAudit && <AuditDialog onClose={() => setShowAudit(false)} />}
      {showUsers && <UsersDialog currentUserID={user.id} onClose={() => setShowUsers(false)} />}
      {showBackups && <BackupsDialog onClose={() => setShowBackups(false)} />}
      {selected && <CardDialog card={selected} user={user} onClose={closeSelected} onAction={action} onRefresh={refreshSelected} dict={dict} />}
    </div>
  );
}

const importMappingFields = [
  { key: 'card.title', label: 'Название карточки' },
  { key: 'card.card_number', label: 'Номер карточки' },
  { key: 'card.research_type', label: 'Тип исследования' },
  { key: 'card.water_body', label: 'Водоём' },
  { key: 'sample.fish_species', label: 'Вид рыбы' },
  { key: 'sample.fish_age', label: 'Возраст рыбы' },
  { key: 'sample.examined_count', label: 'Количество исследованных рыб' },
] as const;
type ImportMappingKey = typeof importMappingFields[number]['key'];

function importMappingPayload(values: Record<ImportMappingKey, string>) {
  const mapping: Record<string, Record<string, string>> = {};
  for (const { key } of importMappingFields) {
    const source = values[key].trim();
    if (!source) continue;
    const [group, field] = key.split('.');
    mapping[group] ||= {};
    mapping[group][field] = source;
  }
  return Object.keys(mapping).length ? JSON.stringify(mapping) : '';
}

function importCandidateLabel(candidate: Record<string, unknown>) {
  const label = candidate.name ?? candidate.label ?? candidate.value ?? candidate.code;
  return typeof label === 'string' ? label : JSON.stringify(candidate);
}

function ImportPreview({ report }: { report: ImportResult }) {
  const summary = report.summary;
  return <section className="import-preview" aria-live="polite">
    <div className="import-preview-summary">
      <div><h3>{report.mode === 'direct_write' ? 'Результат записи' : 'Предпросмотр импорта'}</h3><p className="muted">Пакет #{report.id} · {report.status}</p></div>
      {summary && <p>{summary.created} создано · {summary.validated} проверено · {summary.error} с ошибками · {summary.skipped} пропущено</p>}
    </div>
    {report.files?.map(file => <article className="import-file-preview" key={file.id}>
      <div className="import-file-head"><strong>{file.file_name}</strong><span className={`badge ${file.status === 'error' ? 'import-error' : file.status === 'skipped' ? '' : 'import-ok'}`}>{file.status === 'created' ? 'Создан' : file.status === 'validated' ? 'Проверен' : file.status === 'skipped' ? 'Пропущен' : file.status === 'error' ? 'Ошибка' : file.status}</span></div>
      {file.errors?.map((item, index) => <p className="error" role="alert" key={`${item.code || 'error'}-${index}`}>{item.message}</p>)}
      {file.result?.cards?.map((card, cardIndex) => <section className="import-card-preview" key={`${card.card_number || card.title || 'card'}-${cardIndex}`}>
        <h4>{card.title || 'Название не определено'}</h4>
        <dl className="import-facts">
          {card.card_number && <><dt>Номер</dt><dd>{card.card_number}</dd></>}
          {card.research_type && <><dt>Тип исследования</dt><dd>{card.research_type}</dd></>}
          {card.water_body && <><dt>Водоём</dt><dd>{card.water_body}</dd></>}
          {card.catch_period_text && <><dt>Период отбора</dt><dd>{card.catch_period_text}</dd></>}
          {(card.catch_date_start || card.catch_date_end) && <><dt>Даты отбора</dt><dd>{[card.catch_date_start, card.catch_date_end].filter(Boolean).join(' — ')}</dd></>}
          {(card.analysis_date_start || card.analysis_date_end) && <><dt>Даты анализа</dt><dd>{[card.analysis_date_start, card.analysis_date_end].filter(Boolean).join(' — ')}</dd></>}
          {card.conclusion && <><dt>Заключение</dt><dd>{card.conclusion}</dd></>}
        </dl>
        {card.samples?.length ? <details className="import-detail"><summary>Пробы ({card.samples.length})</summary><ul>{card.samples.map((sample, sampleIndex) => <li key={`${sample.fish_species || 'sample'}-${sampleIndex}`}>
          <strong>{sample.fish_species || 'Вид не определён'}</strong>
          <span>Возраст: {sample.fish_age || '—'} · Исследовано: {sample.examined_count ?? '—'}</span>
          {sample.sample_weight_or_size && <span>Масса/размер: {sample.sample_weight_or_size}</span>}
          {sample.measurements?.map((measurement, index) => <span key={`${measurement.indicator_code || 'measurement'}-${index}`}>{measurement.indicator_code}: {measurement.raw_display_value}</span>)}
          {sample.findings?.map((finding, index) => <span key={`${finding.parasite || 'finding'}-${index}`}>{finding.parasite}{finding.localization ? ` · ${finding.localization}` : ''}</span>)}
        </li>)}</ul></details> : <p className="muted">Пробы не распознаны.</p>}
        {card.methods?.length ? <p><strong>Методы:</strong> {card.methods.map(method => method.name).filter(Boolean).join(', ')}</p> : null}
      </section>)}
      {file.result?.issues?.length ? <section className="import-issues"><h4>Замечания</h4><ul>{file.result.issues.map((issue, index) => <li key={`${issue.code}-${index}`}>
        <strong>{issue.severity === 'error' ? 'Ошибка' : 'Предупреждение'}:</strong> {issue.message}
        {issue.source?.field && <small> · {issue.source.field}{issue.source.table ? `, таблица ${issue.source.table}` : ''}{issue.source.row ? `, строка ${issue.source.row}` : ''}{issue.source.column ? `, столбец ${issue.source.column}` : ''}{issue.source.paragraph ? `, абзац ${issue.source.paragraph}` : ''}</small>}
        {issue.candidates?.length ? <ul>{issue.candidates.map((candidate, candidateIndex) => <li key={candidateIndex}>{importCandidateLabel(candidate)}</li>)}</ul> : null}
      </li>)}</ul></section> : null}
      {file.result?.candidates?.length ? <section className="import-issues"><h4>Варианты сопоставления</h4><ul>{file.result.candidates.map((candidate, index) => <li key={index}>{importCandidateLabel(candidate)}</li>)}</ul></section> : null}
      {file.result?.entity_extraction && <p className="muted">NER: {file.result.entity_extraction.status || 'неизвестно'}{file.result.entity_extraction.entities ? ` · сущностей: ${file.result.entity_extraction.entities.length}` : ''}{file.result.entity_extraction.warning ? ` · ${file.result.entity_extraction.warning}` : ''}{file.result.entity_extraction.warnings?.length ? ` · ${file.result.entity_extraction.warnings.join('; ')}` : ''}</p>}
      {file.result?.references_created?.length ? <section className="import-issues"><h4>Созданные записи справочников</h4><ul>{file.result.references_created.map((reference, index) => <li key={`${reference.table}-${reference.id}-${index}`}>{reference.name} · {reference.table} · ID {reference.id} · {reference.is_active ? 'активна' : 'неактивна'}</li>)}</ul></section> : null}
    </article>)}
  </section>;
}

function ImportOutcome({ result }: { result: ImportResult }) {
  const files = result.files || [];
  const createdFiles = files.filter(file => file.status === 'created');
  const failures = files.filter(file => file.status === 'error');
  const skipped = files.filter(file => file.status === 'skipped');
  const allCreated = result.status === 'completed' && (result.created || 0) > 0 && (result.error || 0) === 0 && (result.skipped || 0) === 0 && files.length > 0 && createdFiles.length === files.length;
  const totals = createdFiles.reduce((sum, file) => ({ cards: sum.cards + (file.result?.cards?.length || 0), samples: sum.samples + (file.result?.cards || []).reduce((count, card) => count + (card.samples?.length || 0), 0) }), { cards: 0, samples: 0 });
  const errors = failures.flatMap(file => (file.errors || []).map(item => `${file.file_name}: ${item.message}`));
  const failed = failures.length > 0 || result.status === 'completed_with_errors';
  const className = allCreated ? 'import-ok' : failed ? 'import-error' : '';
  const label = allCreated ? `Импорт завершён. Файлов: ${createdFiles.length}, карточек: ${totals.cards}, проб: ${totals.samples}` : failed ? `Импорт завершён с ошибками. Создано файлов: ${createdFiles.length}, пропущено: ${skipped.length}, ошибок: ${failures.length}.` : `Импорт завершён. Создано файлов: ${createdFiles.length}, пропущено: ${skipped.length}.`;
  return <section className={`import-outcome banner ${className}`} role={allCreated ? 'status' : failed ? 'alert' : 'status'}>
    <p>{label}</p>
    {errors.length > 0 && <ul>{errors.map((message, index) => <li key={index}>{message}</li>)}</ul>}
    {skipped.map(file => <p key={file.id}>{file.file_name}: пропущен.</p>)}
    <details><summary>Подробности</summary><ImportPreview report={result} /></details>
  </section>;
}

function ImportDialog({ isAdmin, onClose, onDone }: { isAdmin: boolean; onClose: () => void; onDone: (result: ImportResult) => Promise<void> }) {
  const [files, setFiles] = useState<FileList | null>(null);
  const [mapping, setMapping] = useState<Record<ImportMappingKey, string>>({
    'card.title': '', 'card.card_number': '', 'card.research_type': '', 'card.water_body': '',
    'sample.fish_species': '', 'sample.fish_age': '', 'sample.examined_count': '',
  });
  const [preview, setPreview] = useState<ImportResult | null>(null);
  const [confirmWrite, setConfirmWrite] = useState(false);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const readyToWrite = Boolean(isAdmin && preview?.files?.length && preview.files.length === files?.length && preview.files.every(file => file.status === 'validated'));
  const completedWrite = useRef(false);

  async function runImport(mode: 'validate_only' | 'direct_write') {
    if (!files?.length) { setError('Выберите DOCX-файл'); return; }
    if (busy) return;
    if (mode === 'direct_write' && completedWrite.current) return;
    setError(''); setBusy(true);
    if (mode === 'direct_write') completedWrite.current = true;
    try {
      const form = new FormData();
      form.set('mode', mode);
      const mappingValue = importMappingPayload(mapping);
      if (mappingValue) form.set('mapping', mappingValue);
      Array.from(files).forEach(file => form.append('files', file));
      const created = await api<ImportResult>('/imports', { method: 'POST', body: form });
      const report = await api<ImportResult>(`/imports/${created.id}`);
      const result = { ...report, ...(report.summary || {}) };
      if (mode === 'validate_only') {
        setPreview(result);
        setConfirmWrite(false);
      } else {
        await onDone(result);
      }
    } catch (e) { if (mode === 'direct_write') completedWrite.current = false; setError((e as Error).message); }
    finally { setBusy(false); }
  }

  function updateMapping(key: ImportMappingKey, value: string) {
    setMapping(previous => ({ ...previous, [key]: value }));
    setPreview(null);
    setConfirmWrite(false);
    completedWrite.current = false;
  }

  return <div className="overlay" role="dialog" aria-modal="true" aria-label="Диалог приложения"><form className="panel dialog import-dialog" onSubmit={event => { event.preventDefault(); void runImport('validate_only'); }}>
    <div className="dialog-head"><h2>Импорт DOCX</h2><button type="button" className="link" disabled={busy} onClick={onClose}>Закрыть</button></div>
    <label>Файлы DOCX<input type="file" multiple accept=".docx,application/vnd.openxmlformats-officedocument.wordprocessingml.document" disabled={busy} onChange={event => { setFiles(event.target.files); setPreview(null); setConfirmWrite(false); completedWrite.current = false; }} /></label>
    <p className="muted">Сначала проверьте распознанные карточки. Ошибка одного файла не отменяет остальные.</p>
    <details className="import-mapping"><summary>Сопоставить подписи полей документа</summary>
      <p className="muted">Если подпись в DOCX отличается, укажите её текст до двоеточия. Пустые поля используют стандартное распознавание.</p>
      <div className="import-mapping-grid">{importMappingFields.map(field => <label key={field.key}>{field.label}<input value={mapping[field.key]} disabled={busy} placeholder="Например: Тип исследования" onChange={event => updateMapping(field.key, event.target.value)} /></label>)}</div>
    </details>
    {error && <ErrorNotice message={error} className="banner" />}
    <button type="submit" disabled={busy}>{busy ? 'Проверка…' : 'Проверить и показать предпросмотр'}</button>
    {preview && <ImportPreview report={preview} />}
    {preview && isAdmin && <div className="import-write">
      {readyToWrite
        ? <label className="import-confirm"><input type="checkbox" checked={confirmWrite} disabled={busy} onChange={event => setConfirmWrite(event.target.checked)} />Создать карточки из этих же файлов</label>
        : <p className="muted">Запись доступна только если все файлы прошли проверку без ошибок. Исправьте сопоставление и запустите проверку снова.</p>}
      <button type="button" disabled={busy || !readyToWrite || !confirmWrite} onClick={() => void runImport('direct_write')}>{busy ? 'Запись…' : 'Записать проверенные файлы'}</button>
    </div>}
    {preview && !isAdmin && <p className="muted">Прямая запись доступна только администратору.</p>}
  </form></div>;
}

function CreateForm({ dict, onClose, onCreated }: { dict: Dictionaries; onClose: () => void; onCreated: (id: number) => void }) {
  const [form, setForm] = useState({ title: '', research_type_id: dict.research_types[0]?.id || 0, water_body_id: dict.water_bodies[0]?.id || 0, fishing_gear_id: 0, catch_period_text: '', catch_date_start: '', catch_date_end: '', analysis_date_start: '', analysis_date_end: '', conclusion: '' }); const [error, setError] = useState(''); const titleRef = useRef<HTMLInputElement>(null);
  function set(key: string, value: string | number) { setForm(previous => ({ ...previous, [key]: value })); }
  async function submit(event: FormEvent) {
    event.preventDefault();
    setError('');
    try {
      const { matches } = await api<{ matches: Array<{ card_number: string; title: string }> }>('/research-cards/duplicate-check', { method: 'POST', body: JSON.stringify({ title: form.title, water_body_id: form.water_body_id, catch_date_start: form.catch_date_start, catch_date_end: form.catch_date_end }) });
      if (matches.length && !window.confirm(`Возможные дубликаты:\n${matches.map(item => `${item.card_number}: ${item.title}`).join('\n')}\nВсё равно создать карточку?`)) return;
      const card = await api<CardDetails>('/research-cards/', { method: 'POST', body: JSON.stringify({ ...form, fishing_gear_id: form.fishing_gear_id || null }) });
      onCreated(card.id);
    } catch (e) { setError((e as Error).message); requestAnimationFrame(() => titleRef.current?.focus()); }
  }
  return <div className="overlay" role="dialog" aria-modal="true" aria-label="Диалог приложения"><form className="panel dialog" onSubmit={submit} aria-labelledby="create-card-heading"><div className="dialog-head"><h2 id="create-card-heading">Новая карточка</h2><button type="button" className="link" onClick={onClose}>Закрыть</button></div>{error && <p className="error" role="alert" tabIndex={-1}>{error}</p>}<label>Название<input data-dialog-initial-focus ref={titleRef} required value={form.title} onChange={e => set('title', e.target.value)} /></label><div className="form-grid"><label>Тип<select value={form.research_type_id} onChange={e => set('research_type_id', Number(e.target.value))}>{dict.research_types.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></label><><label>Водоём<select value={form.water_body_id} onChange={e => set('water_body_id', Number(e.target.value))}>{dict.water_bodies.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></label><label>Орудие лова<select value={form.fishing_gear_id} onChange={e => set('fishing_gear_id', Number(e.target.value))}><option value={0}>Не указано</option>{dict.fishing_gears.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></label></></div><label>Период промысла<input value={form.catch_period_text} onChange={e => set('catch_period_text', e.target.value)} /></label><div className="form-grid"><label>Начало отбора<input type="date" value={form.catch_date_start} onChange={e => set('catch_date_start', e.target.value)} /></label><label>Окончание отбора<input type="date" value={form.catch_date_end} onChange={e => set('catch_date_end', e.target.value)} /></label><label>Начало анализа<input type="date" value={form.analysis_date_start} onChange={e => set('analysis_date_start', e.target.value)} /></label><label>Окончание анализа<input type="date" value={form.analysis_date_end} onChange={e => set('analysis_date_end', e.target.value)} /></label></div><label>Заключение<textarea value={form.conclusion} onChange={e => set('conclusion', e.target.value)} /></label><button type="submit">Сохранить черновик</button></form></div>;
}

function CardDialog({ card, user, onClose, onAction, onRefresh, dict }: { card: CardDetails; user: User; onClose: () => void; onAction: (path: string, body?: object) => Promise<void>; onRefresh: () => Promise<void>; dict: Dictionaries }) {
  const [comment, setComment] = useState('');
  const [error, setErrorState] = useState('');
  const [draft, setDraft] = useState('');
  const [busy, setBusy] = useState(false);
  const [templateType, setTemplateType] = useState('protocol');
  function setError(message: string) { setErrorState(message); }
  async function runAction(path: string, body?: object) {
    setBusy(true);
    setError('');
    try { await onAction(path, body); }
    catch (reason) { setError((reason as Error).message); }
    finally { setBusy(false); }
  }
  const editable = card.status === 'draft' && (user.role === 'researcher' || user.role === 'admin');
  async function generate() { setBusy(true); try { const result = await api<{ download_url: string }>(`/research-cards/${card.id}/documents?template_type=${templateType}`, { method: 'POST', body: JSON.stringify({}) }); window.open(result.download_url, '_blank'); } catch (e) { setError((e as Error).message); } finally { setBusy(false); } }
  async function aiDraft() { setBusy(true); try { const result = await api<{ draft?: string; status?: string }>(`/ai/conclusion-draft`, { method: 'POST', body: JSON.stringify({ research_card_id: card.id }) }); setDraft(result.draft || `Статус AI: ${result.status || 'получен'}`); } catch (e) { setError((e as Error).message); } finally { setBusy(false); } }
  return (
    <div className="overlay" role="dialog" aria-modal="true" aria-label="Диалог приложения">
      <section className="panel dialog">
        <div className="dialog-head"><div><p className="eyebrow">{card.card_number}</p><h2>{card.title}</h2></div><button className="link" onClick={onClose}>Закрыть</button></div>
        <dl className="facts">
          <dt>Статус</dt><dd><span className={`badge ${card.status}`}>{card.status_name}</span></dd>
          <dt>Тип</dt><dd>{card.research_type}</dd>
          <dt>Водоём</dt><dd>{card.water_body}</dd>
          <dt>Период</dt><dd>{card.catch_date_start || '—'} — {card.catch_date_end || '—'}</dd>
        </dl>
        <CardEditForm card={card} editable={editable} onRefresh={onRefresh} />
        <MethodsForm card={card} user={user} dict={dict} onRefresh={onRefresh} />
        <div className="dialog-actions">
          <label>Тип документа<select aria-label="Тип документа" value={templateType} onChange={event => setTemplateType(event.target.value)}><option value="protocol">Протокол</option><option value="appendix_a">Приложение А</option></select></label>
          <button className="secondary" onClick={generate} disabled={busy}>Сформировать DOCX</button>
          <button className="secondary" onClick={aiDraft} disabled={busy}>AI-черновик</button>
          <CardIndexButton cardID={card.id} onIndexed={onRefresh} />
        </div>
        {draft && <section className="result"><h3>Черновик заключения</h3><p>{draft}</p></section>}
        <h3>Пробы</h3>
        {card.samples.length ? card.samples.map(item => (
          <section className="subpanel" key={item.id}>
            <strong>{item.fish_species}</strong>
            <p className="muted">
              Обследовано: {item.examined_count ?? '—'}; возраст: {item.fish_age || '—'}; вес/размер: {item.sample_weight_or_size || '—'}; санитарный статус: {dict.sanitary_statuses.find(option => option.id === item.sanitary_status_id)?.name || '—'}; паразиты в мышцах: {item.parasites_in_muscles_absent == null ? '—' : item.parasites_in_muscles_absent ? 'отсутствуют' : 'обнаружены'}
            </p>
            {item.note && <p>{item.note}</p>}
            <SampleEditForm cardID={card.id} item={item} editable={editable} dict={dict} onRefresh={onRefresh} />
            <SampleResults cardID={card.id} item={item} editable={editable} dict={dict} onRefresh={onRefresh} />
          </section>
        )) : <p className="muted">Проб пока нет.</p>}
        {editable && <SampleCreateForm cardID={card.id} dict={dict} onRefresh={onRefresh} />}
        {card.status === 'in_review' && (user.role === 'lab_manager' || user.role === 'admin') && <label>Комментарий возврата<textarea value={comment} onChange={event => setComment(event.target.value)} /></label>}
        <div className="dialog-actions">
          {card.status === 'draft' && <button disabled={busy} onClick={() => void runAction(`/research-cards/${card.id}/submit`)}>Отправить на проверку</button>}
          {card.status === 'in_review' && (user.role === 'lab_manager' || user.role === 'admin') && <><button disabled={busy} onClick={() => void runAction(`/research-cards/${card.id}/approve`)}>Утвердить</button><button className="secondary" disabled={busy} onClick={() => void runAction(`/research-cards/${card.id}/return`, { comment })}>Вернуть</button></>}
          {card.status === 'approved' && (user.role === 'lab_manager' || user.role === 'admin') && <button disabled={busy} onClick={() => void runAction(`/research-cards/${card.id}/archive`)}>Архивировать</button>}
        </div>
        {error && <ErrorNotice message={error} />}
      </section>
    </div>
  );
}
type MeasurementFields = { indicator_id: number; value_qualifier: string; numeric_value: string; text_value: string; boolean_value: string; uncertainty_value: string; raw_display_value: string };

function SampleResults({ cardID, item, editable, dict, onRefresh }: { cardID: number; item: Sample; editable: boolean; dict: Dictionaries; onRefresh: () => Promise<void> }) {
  const [measurement, setMeasurement] = useState<MeasurementFields>(() => ({
    indicator_id: dict.indicators[0]?.id || 0,
    value_qualifier: 'exact',
    numeric_value: '',
    text_value: '',
    boolean_value: '',
    uncertainty_value: '',
    raw_display_value: '',
  }));
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const selectedIndicator = dict.indicators.find(option => option.id === measurement.indicator_id);
  const measurements = item.measurements || [];

  async function saveMeasurement(event: FormEvent) {
    event.preventDefault();
    const numericValue = selectedIndicator?.value_kind === 'numeric' && measurement.numeric_value.trim() !== '' ? Number(measurement.numeric_value) : null;
    const textValue = measurement.text_value === '' ? null : measurement.text_value;
    const booleanValue = measurement.boolean_value === '' ? null : measurement.boolean_value === 'true';
    const uncertaintyValue = measurement.uncertainty_value.trim() === '' ? null : Number(measurement.uncertainty_value);
    const rawDisplayValue = measurement.raw_display_value.trim() === '' ? null : measurement.raw_display_value;
    const typedValue = selectedIndicator?.value_kind === 'numeric' ? numericValue
      : selectedIndicator?.value_kind === 'text' ? textValue
        : selectedIndicator?.value_kind === 'boolean' ? booleanValue : null;
    setError('');
    if ((numericValue != null && !Number.isFinite(numericValue)) || (uncertaintyValue != null && (!Number.isFinite(uncertaintyValue) || uncertaintyValue < 0))) {
      setError('Проверьте числовое значение и погрешность.');
      return;
    }
    if (typedValue == null && rawDisplayValue == null) {
      setError('Укажите результат измерения или исходную запись.');
      return;
    }
    setBusy(true);
    try {
      await api(`/research-cards/${cardID}/samples/${item.id}/measurements`, { method: 'POST', body: JSON.stringify({
        indicator_id: Number(measurement.indicator_id),
        value_qualifier: measurement.value_qualifier,
        numeric_value: selectedIndicator?.value_kind === 'numeric' ? numericValue : null,
        text_value: selectedIndicator?.value_kind === 'text' ? textValue : null,
        boolean_value: selectedIndicator?.value_kind === 'boolean' ? booleanValue : null,
        uncertainty_value: uncertaintyValue,
        raw_display_value: rawDisplayValue,
      }) });
      setMeasurement(previous => ({ ...previous, numeric_value: '', text_value: '', boolean_value: '', uncertainty_value: '', raw_display_value: '' }));
      await onRefresh();
    } catch (reason) { setError((reason as Error).message); }
    finally { setBusy(false); }
  }

  return <>
    {measurements.length ? <ul>{measurements.map(value => (
      <li key={value.id}>{value.indicator}: {formatMeasurement(value)}</li>
    ))}</ul> : <p className="muted">Измерений нет.</p>}
    <FindingsList sample={item} dict={dict} />
    {editable && <>
      <form className="inline-form" onSubmit={saveMeasurement} aria-busy={busy}>
        <label>Показатель<select value={measurement.indicator_id} onChange={event => setMeasurement(previous => ({ ...previous, indicator_id: Number(event.target.value) }))}>{dict.indicators.map(option => <option key={option.id} value={option.id}>{option.name}</option>)}</select></label>
        <label>Квалификатор значения<select value={measurement.value_qualifier} onChange={event => setMeasurement(previous => ({ ...previous, value_qualifier: event.target.value }))}><option value="exact">Точное</option><option value="less_than">Меньше предела</option><option value="greater_than">Больше предела</option><option value="not_detected">Не обнаружено</option></select></label>
        {selectedIndicator?.value_kind === 'text'
          ? <label>Текстовое значение<input value={measurement.text_value} onChange={event => setMeasurement(previous => ({ ...previous, text_value: event.target.value }))} /></label>
          : selectedIndicator?.value_kind === 'boolean'
            ? <label>Булево значение<select value={measurement.boolean_value} onChange={event => setMeasurement(previous => ({ ...previous, boolean_value: event.target.value }))}><option value="">Выберите значение</option><option value="true">Да</option><option value="false">Нет</option></select></label>
            : <label>Числовое значение<input type="number" step="any" value={measurement.numeric_value} onChange={event => setMeasurement(previous => ({ ...previous, numeric_value: event.target.value }))} /></label>}
        <label>Погрешность<input type="number" min="0" step="any" value={measurement.uncertainty_value} onChange={event => setMeasurement(previous => ({ ...previous, uncertainty_value: event.target.value }))} /></label>
        <label>Исходная запись<input value={measurement.raw_display_value} onChange={event => setMeasurement(previous => ({ ...previous, raw_display_value: event.target.value }))} /></label>
        <button className="secondary" disabled={busy}>{busy ? 'Сохраняю…' : 'Добавить показатель'}</button>
      </form>
      {error && <ErrorNotice message={error} />}
      <FindingForm cardID={cardID} sampleID={item.id} dict={dict} onRefresh={onRefresh} />
    </>}
  </>;
}

function CardIndexButton({ cardID, onIndexed }: { cardID: number; onIndexed: () => Promise<void> }) {
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');
  async function indexCard() {
    setBusy(true); setMessage(''); setError('');
    try {
      const result = await api<{ indexed_chunks: number }>(`/research-cards/${cardID}/index`, { method: 'POST' });
      setMessage(`Индекс обновлён: ${result.indexed_chunks} фрагментов. Индексируются сохранённые данные карточки.`);
      try { await onIndexed(); }
      catch { setError('Индекс обновлён, но карточку не удалось обновить. Повторно откройте её.'); }
    } catch (reason) {
      const failure = reason as ApiResponseError;
      setError(failure.code === 'card_changed'
        ? 'Карточка изменилась. Обновите её и повторите индексацию; несохранённый ввод сохранён.'
        : failure.message || 'Не удалось обновить индекс. Проверьте доступность AI и повторите попытку.');
    } finally { setBusy(false); }
  }
  return <div className="index-card-action" aria-busy={busy}>
    <button type="button" className="secondary" onClick={indexCard} disabled={busy}>{busy ? 'Обновляю индекс…' : 'Обновить индекс'}</button>
    {message && <p role="status">{message}</p>}
    {error && <ErrorNotice message={error} />}
  </div>;
}

function SampleCreateForm({ cardID, dict, onRefresh }: { cardID: number; dict: Dictionaries; onRefresh: () => Promise<void> }) {
  const [values, setValues] = useState({ fish_species_id: dict.fish_species[0]?.id || 0, sanitary_status_id: '', examined_count: '0', fish_age: '', sample_weight_or_size: '', parasites_in_muscles_absent: '', note: '' });
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError('');
    try {
      const { examined_count, ...sampleValues } = values;
      await api(`/research-cards/${cardID}/samples`, { method: 'POST', body: JSON.stringify({
        ...sampleValues,
        fish_species_id: Number(values.fish_species_id),
        sanitary_status_id: values.sanitary_status_id === '' ? null : Number(values.sanitary_status_id),
        ...(examined_count.trim() === '' ? {} : { examined_count: Number(examined_count) }),
        parasites_in_muscles_absent: values.parasites_in_muscles_absent === 'true',
      }) });
      await onRefresh();
      setValues(previous => ({ ...previous, sanitary_status_id: '', examined_count: '0', fish_age: '', sample_weight_or_size: '', parasites_in_muscles_absent: '', note: '' }));
    } catch (reason) { setError((reason as Error).message); }
    finally { setBusy(false); }
  }
  return <form className="sample-form" onSubmit={submit} aria-busy={busy}>
    <select aria-label="Вид рыбы" required value={values.fish_species_id} onChange={event => setValues(previous => ({ ...previous, fish_species_id: Number(event.target.value) }))}>{dict.fish_species.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select>
    <select aria-label="Санитарный статус" value={values.sanitary_status_id} onChange={event => setValues(previous => ({ ...previous, sanitary_status_id: event.target.value }))}><option value="">Статус не указан</option>{dict.sanitary_statuses.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select>
    <input type="number" min="0" step="1" placeholder="Обследовано" aria-label="Обследовано" value={values.examined_count} onChange={event => setValues(previous => ({ ...previous, examined_count: event.target.value }))} />
    <input placeholder="Возраст" aria-label="Возраст" value={values.fish_age} onChange={event => setValues(previous => ({ ...previous, fish_age: event.target.value }))} />
    <input placeholder="Вес/размер" aria-label="Вес или размер" value={values.sample_weight_or_size} onChange={event => setValues(previous => ({ ...previous, sample_weight_or_size: event.target.value }))} />
    <select aria-label="Паразиты в мышцах отсутствуют" required value={values.parasites_in_muscles_absent} onChange={event => setValues(previous => ({ ...previous, parasites_in_muscles_absent: event.target.value }))}><option value="">Паразиты в мышцах?</option><option value="true">Отсутствуют</option><option value="false">Обнаружены</option></select>
    <input placeholder="Примечание" aria-label="Примечание к пробе" value={values.note} onChange={event => setValues(previous => ({ ...previous, note: event.target.value }))} />
    <button className="secondary" disabled={busy}>{busy ? 'Сохраняю…' : 'Добавить пробу'}</button>
    {error && <ErrorNotice message={error} />}
  </form>;
}

type FindingNumericField = 'infected_count' | 'extensity_percent' | 'intensity_mean' | 'amplitude_min' | 'amplitude_max' | 'abundance_index' | 'average_number';
function FindingForm({ cardID, sampleID, dict, onRefresh }: { cardID: number; sampleID: number; dict: Dictionaries; onRefresh: () => Promise<void> }) {
  const [values, setValues] = useState({ parasite_id: dict.parasites[0]?.id || 0, localization_id: '', infected_count: '', extensity_percent: '', intensity_mean: '', amplitude_min: '', amplitude_max: '', abundance_index: '', average_number: '' });
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  async function submit(event: FormEvent) {
    event.preventDefault();
    setError('');
    const numericInputs = [values.infected_count, values.extensity_percent, values.intensity_mean, values.amplitude_min, values.amplitude_max, values.abundance_index, values.average_number];
    if (numericInputs.some(value => value.trim() !== '' && !Number.isFinite(Number(value)))) {
      setError('Проверьте числовые показатели.');
      return;
    }
    setBusy(true);
    const optionalNumber = (value: string) => value.trim() === '' ? null : Number(value);
    try {
      await api(`/research-cards/${cardID}/samples/${sampleID}/parasitology`, { method: 'POST', body: JSON.stringify({
        parasite_id: Number(values.parasite_id),
        localization_id: optionalNumber(values.localization_id),
        infected_count: optionalNumber(values.infected_count),
        extensity_percent: optionalNumber(values.extensity_percent),
        intensity_mean: optionalNumber(values.intensity_mean),
        amplitude_min: optionalNumber(values.amplitude_min),
        amplitude_max: optionalNumber(values.amplitude_max),
        abundance_index: optionalNumber(values.abundance_index),
        average_number: optionalNumber(values.average_number),
      }) });
      setValues(previous => ({ ...previous, infected_count: '', extensity_percent: '', intensity_mean: '', amplitude_min: '', amplitude_max: '', abundance_index: '', average_number: '' }));
      await onRefresh();
    } catch (reason) { setError((reason as Error).message); }
    finally { setBusy(false); }
  }
  const numeric = (name: string, key: FindingNumericField, min = 0, max?: number, step = 'any') => <label>{name}<input type="number" min={min} max={max} step={step} value={values[key]} onChange={event => setValues(previous => ({ ...previous, [key]: event.target.value }))} /></label>;
  return <form className="inline-form" onSubmit={submit} aria-busy={busy}>
    <label>Паразит<select required value={values.parasite_id} onChange={event => setValues(previous => ({ ...previous, parasite_id: Number(event.target.value) }))}>{dict.parasites.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></label>
    <label>Локализация<select value={values.localization_id} onChange={event => setValues(previous => ({ ...previous, localization_id: event.target.value }))}><option value="">Локализация не указана</option>{dict.organ_localizations.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></label>
    {numeric('Заражено', 'infected_count', 0, undefined, '1')}
    {numeric('Экстенсивность %', 'extensity_percent', 0, 100)}
    {numeric('Средняя интенсивность', 'intensity_mean')}
    {numeric('Амплитуда от', 'amplitude_min', 0, undefined, '1')}
    {numeric('Амплитуда до', 'amplitude_max', 0, undefined, '1')}
    {numeric('Индекс обилия', 'abundance_index')}
    {numeric('Среднее число', 'average_number')}
    <button className="secondary" disabled={busy}>{busy ? 'Сохраняю…' : 'Добавить паразитологию'}</button>
    {error && <ErrorNotice message={error} />}
  </form>;
}

function FindingsList({ sample, dict }: { sample: Sample; dict: Dictionaries }) {
  const findings = sample.parasitology_findings || [];
  if (!findings.length) return <p className="muted">Паразитологических находок нет.</p>;
  const show = (value: number | null | undefined) => value == null ? '—' : String(value);
  return <ul>{findings.map(item => <li key={item.id}>{item.parasite}; локализация: {dict.organ_localizations.find(option => option.id === item.localization_id)?.name || '—'}; заражено: {show(item.infected_count)}; экстенсивность: {item.extensity_percent == null ? '—' : `${item.extensity_percent}%`}; средняя интенсивность: {show(item.intensity_mean)}; амплитуда: {item.amplitude_min == null && item.amplitude_max == null ? '—' : `${show(item.amplitude_min)}–${show(item.amplitude_max)}`}; индекс обилия: {show(item.abundance_index)}; среднее число: {show(item.average_number)}</li>)}</ul>;
}



type DraftFields = {
  title: string;
  catch_period_text: string;
  catch_date_start: string;
  catch_date_end: string;
  analysis_date_start: string;
  analysis_date_end: string;
  conclusion: string;
};

function cardDraftFields(card: CardDetails): DraftFields {
  return {
    title: card.title,
    catch_period_text: card.catch_period_text || '',
    catch_date_start: card.catch_date_start || '',
    catch_date_end: card.catch_date_end || '',
    analysis_date_start: card.analysis_date_start || '',
    analysis_date_end: card.analysis_date_end || '',
    conclusion: card.conclusion || '',
  };
}

function preserveInputFields<T extends Record<string, string>>(current: T, baseline: T, incoming: T): T {
  const merged = { ...incoming };
  for (const key of Object.keys(incoming) as Array<keyof T>) {
    if (current[key] !== baseline[key]) merged[key] = current[key];
  }
  return merged;
}

function CardEditForm({ card, editable, onRefresh }: { card: CardDetails; editable: boolean; onRefresh: () => Promise<void> }) {
  const [values, setValues] = useState<DraftFields>(() => cardDraftFields(card));
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const baseline = useRef(cardDraftFields(card));
  const entityID = useRef(card.id);
  useEffect(() => {
    const incoming = cardDraftFields(card);
    const previous = baseline.current;
    const sameCard = entityID.current === card.id;
    setValues(current => sameCard ? preserveInputFields(current, previous, incoming) : incoming);
    baseline.current = incoming;
    entityID.current = card.id;
  }, [card]);
  function set(key: keyof DraftFields, value: string) { setValues(previous => ({ ...previous, [key]: value })); }
  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true); setError('');
    try {
      await api(`/research-cards/${card.id}/`, { method: 'PATCH', body: JSON.stringify(values) });
      await onRefresh();
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  }
  if (!editable) return null;
  return <details className="card-edit" open><summary>Основные поля карточки</summary><form className="form-grid" onSubmit={submit}><label>Название<input required value={values.title} onChange={event => set('title', event.target.value)} /></label><label>Период промысла<input value={values.catch_period_text} onChange={event => set('catch_period_text', event.target.value)} /></label><label>Начало отбора<input type="date" value={values.catch_date_start} onChange={event => set('catch_date_start', event.target.value)} /></label><label>Окончание отбора<input type="date" value={values.catch_date_end} onChange={event => set('catch_date_end', event.target.value)} /></label><label>Начало анализа<input type="date" value={values.analysis_date_start} onChange={event => set('analysis_date_start', event.target.value)} /></label><label>Окончание анализа<input type="date" value={values.analysis_date_end} onChange={event => set('analysis_date_end', event.target.value)} /></label><label>Заключение<textarea value={values.conclusion} onChange={event => set('conclusion', event.target.value)} /></label>{error && <ErrorNotice message={error} />}<button disabled={busy}>{busy ? 'Сохраняю…' : 'Сохранить поля карточки'}</button></form></details>;
}


type SampleEditFields = {
  fish_age: string;
  sanitary_status_id: string;
  examined_count: string;
  sample_weight_or_size: string;
  parasites_in_muscles_absent: string;
  note: string;
};

function sampleEditFields(item: Sample): SampleEditFields {
  return {
    fish_age: item.fish_age ?? '',
    sanitary_status_id: item.sanitary_status_id == null ? '' : String(item.sanitary_status_id),
    examined_count: item.examined_count == null ? '' : String(item.examined_count),
    sample_weight_or_size: item.sample_weight_or_size ?? '',
    parasites_in_muscles_absent: item.parasites_in_muscles_absent == null ? '' : String(item.parasites_in_muscles_absent),
    note: item.note ?? '',
  };
}

function SampleEditForm({ cardID, item, editable, dict, onRefresh }: { cardID: number; item: Sample; editable: boolean; dict: Dictionaries; onRefresh: () => Promise<void> }) {
  const [values, setValues] = useState<SampleEditFields>(() => sampleEditFields(item));
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const identity = useRef(`${cardID}:${item.id}`);
  const baseline = useRef(sampleEditFields(item));
  useEffect(() => {
    const incoming = sampleEditFields(item);
    const previous = baseline.current;
    const sameSample = identity.current === `${cardID}:${item.id}`;
    setValues(current => sameSample ? preserveInputFields(current, previous, incoming) : incoming);
    identity.current = `${cardID}:${item.id}`;
    baseline.current = incoming;
  }, [cardID, item]);
  function set(key: keyof SampleEditFields, value: string) { setValues(previous => ({ ...previous, [key]: value })); }
  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true); setError('');
    const body = {
      ...(values.fish_age !== '' ? { fish_age: values.fish_age } : {}),
      ...(values.examined_count.trim() !== '' ? { examined_count: Number(values.examined_count) } : {}),
      ...(values.sample_weight_or_size !== '' ? { sample_weight_or_size: values.sample_weight_or_size } : {}),
      ...(values.note !== '' ? { note: values.note } : {}),
      ...(values.sanitary_status_id !== '' ? { sanitary_status_id: Number(values.sanitary_status_id) } : {}),
      ...(values.parasites_in_muscles_absent !== '' ? { parasites_in_muscles_absent: values.parasites_in_muscles_absent === 'true' } : {}),
    };
    try {
      await api(`/research-cards/${cardID}/samples/${item.id}`, { method: 'PATCH', body: JSON.stringify(body) });
      await onRefresh();
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  }
  if (!editable) return null;
  return <details className="card-edit"><summary>Изменить пробу</summary><form className="form-grid" onSubmit={submit}><p>Вид рыбы: {item.fish_species}</p><label>Возраст<input value={values.fish_age} onChange={event => set('fish_age', event.target.value)} /></label><label>Санитарный статус<select value={values.sanitary_status_id} onChange={event => set('sanitary_status_id', event.target.value)}><option value="">Не изменять</option>{dict.sanitary_statuses.map(option => <option key={option.id} value={option.id}>{option.name}</option>)}</select></label><label>Обследовано<input type="number" min="0" step="1" value={values.examined_count} onChange={event => set('examined_count', event.target.value)} /><small>Не заполняйте, если не нужно изменять количество.</small></label><label>Вес/размер<input value={values.sample_weight_or_size} onChange={event => set('sample_weight_or_size', event.target.value)} /></label><label>Паразиты в мышцах отсутствуют<select value={values.parasites_in_muscles_absent} onChange={event => set('parasites_in_muscles_absent', event.target.value)}><option value="">Не изменять</option><option value="true">Да</option><option value="false">Нет</option></select></label><label>Примечание<textarea value={values.note} onChange={event => set('note', event.target.value)} /></label>{error && <ErrorNotice message={error} />}<button disabled={busy}>{busy ? 'Сохраняю…' : 'Сохранить пробу'}</button></form></details>;
}
function MethodsForm({ card, user, dict, onRefresh }: { card: CardDetails; user: User; dict: Dictionaries; onRefresh: () => Promise<void> }) {
  const [methodID, setMethodID] = useState(dict.research_methods[0]?.id || 0); const [note, setNote] = useState(''); const [error, setError] = useState('');
  const editable = card.status === 'draft' && (user.role === 'researcher' || user.role === 'admin');
  async function submit(event: FormEvent) { event.preventDefault(); try { await api(`/research-cards/${card.id}/methods`, { method: 'POST', body: JSON.stringify({ method_id: Number(methodID), note }) }); setNote(''); await onRefresh(); } catch (e) { setError((e as Error).message); } }
  return <section className="subpanel"><h3>Методы исследования</h3>{card.methods?.length ? <ul>{card.methods.map(item => <li key={item.id}>{item.method}{item.note ? ` — ${item.note}` : ''}</li>)}</ul> : <p className="muted">Методы не указаны.</p>}{editable && <form className="inline-form" onSubmit={submit}><select value={methodID} onChange={e => setMethodID(Number(e.target.value))}>{dict.research_methods.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select><input placeholder="Примечание" value={note} onChange={e => setNote(e.target.value)} /><button className="secondary">Добавить метод</button></form>}{error && <ErrorNotice message={error} />}</section>;
}

function UsersDialog({ currentUserID, onClose }: { currentUserID: number; onClose: () => void }) {
  type AdminUser = { id: number; full_name: string; login: string; position: string; is_active: boolean; department_id: number; department: string; role: string; role_name: string };
  const [users, setUsers] = useState<AdminUser[]>([]);
  const [form, setForm] = useState({ full_name: '', login: '', position: '', department_id: 0, role_code: 'researcher', password: '' });
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  async function load() {
    try { setUsers((await api<{ items: AdminUser[] }>('/admin/users')).items); setError(''); }
    catch (e) { setError((e as Error).message); }
  }
  useEffect(() => { void load(); }, []);
  const departments = Array.from(new Map(users.map(item => [item.department_id, item.department])).entries());
  async function create(event: FormEvent) {
    event.preventDefault(); setBusy(true); setError('');
    try {
      await api('/admin/users', { method: 'POST', body: JSON.stringify(form) });
      setForm({ ...form, full_name: '', login: '', position: '', password: '' }); await load();
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  }
  async function deactivate(item: AdminUser) {
    if (!window.confirm(`Отключить учётную запись ${item.full_name}?`)) return;
    try { await api(`/admin/users/${item.id}/deactivate`, { method: 'POST', body: JSON.stringify({}) }); await load(); }
    catch (e) { setError((e as Error).message); }
  }
  return <div className="overlay" role="dialog" aria-modal="true" aria-label="Диалог приложения"><section className="panel dialog"><div className="dialog-head"><h2>Пользователи</h2><button className="link" onClick={onClose}>Закрыть</button></div><form className="form-grid" onSubmit={create}><label>ФИО<input required value={form.full_name} onChange={e => setForm({ ...form, full_name: e.target.value })} /></label><label>Логин<input required value={form.login} onChange={e => setForm({ ...form, login: e.target.value })} /></label><label>Должность<input value={form.position} onChange={e => setForm({ ...form, position: e.target.value })} /></label><label>Подразделение<select required value={form.department_id} onChange={e => setForm({ ...form, department_id: Number(e.target.value) })}><option value={0} disabled>Выберите подразделение</option>{departments.map(([id, name]) => <option key={id} value={id}>{name}</option>)}</select></label><label>Роль<select value={form.role_code} onChange={e => setForm({ ...form, role_code: e.target.value })}><option value="researcher">Исследователь</option><option value="lab_manager">Заведующий лабораторией</option><option value="admin">Администратор</option></select></label><label>Пароль<input type="password" required minLength={12} maxLength={72} value={form.password} onChange={e => setForm({ ...form, password: e.target.value })} /></label><button disabled={busy || departments.length === 0}>{busy ? 'Создаю…' : 'Создать пользователя'}</button></form>{departments.length === 0 && <p className="muted">Сначала создайте пользователя с подразделением через bootstrap-команду.</p>}{error && <ErrorNotice message={error} />}<h3>Учётные записи</h3><ul>{users.map(item => <li key={item.id}>{item.full_name} · {item.role_name} · {item.department} · {item.is_active ? 'активен' : 'отключён'}{item.is_active && item.id !== currentUserID && <button className="link" onClick={() => deactivate(item)}>Отключить</button>}</li>)}</ul></section></div>;
}

function BackupsDialog({ onClose }: { onClose: () => void }) {
  const [items, setItems] = useState<Array<{ file: string; size_bytes: number; modified_at: string }>>([]);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState(false);
  async function load() {
    try { setItems((await api<{ items: typeof items }>('/admin/backups')).items); setError(''); }
    catch (e) { setError((e as Error).message); }
  }
  useEffect(() => { void load(); }, []);
  async function create() {
    setBusy(true); setError(''); setNotice('');
    try {
      const result = await api<{ file: string }>('/admin/backup', { method: 'POST', body: JSON.stringify({}) });
      setNotice(`Создана копия ${result.file}`); await load();
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  }
  return <div className="overlay" role="dialog" aria-modal="true" aria-label="Диалог приложения"><section className="panel dialog"><div className="dialog-head"><h2>Резервные копии</h2><button className="link" onClick={onClose}>Закрыть</button></div><p className="muted">Последние семь копий на сервере. Восстановление выполняет администратор сервера.</p><button className="secondary" disabled={busy} onClick={create}>{busy ? 'Создаю…' : 'Создать копию сейчас'}</button>{notice && <p role="status">{notice}</p>}{error && <ErrorNotice message={error} />}<ul>{items.map(item => <li key={item.file}>{item.file} · {(item.size_bytes / 1048576).toFixed(1)} МиБ · {new Date(item.modified_at).toLocaleString('ru-RU')}</li>)}</ul>{!error && items.length === 0 && <p className="muted">Резервных копий пока нет.</p>}</section></div>;
}
function AuditDialog({ onClose }: { onClose: () => void }) {
  type AuditItem = { id: number; actor_user_id: number | null; actor_name: string; action: string; entity_name: string; entity_id: string | null; occurred_at: string; correlation_id: string | null };
  const [items, setItems] = useState<AuditItem[]>([]);
  const [page, setPage] = useState(1);
  const [total, setTotal] = useState(0);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(true);
  const pageSize = 50;
  const maxPage = Math.max(1, Math.ceil(total / pageSize));
  async function load(requestedPage = page) {
    setBusy(true);
    try {
      const result = await api<{ items: AuditItem[]; page: number; page_size: number; total: number }>(`/audit?page=${requestedPage}&page_size=${pageSize}`);
      setItems(result.items); setPage(result.page); setTotal(result.total); setError('');
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  }
  useEffect(() => { void load(1); }, []);
  return <div className="overlay" role="dialog" aria-modal="true" aria-label="Диалог приложения"><section className="panel dialog"><div className="dialog-head"><h2>Журнал действий</h2><button className="link" onClick={onClose}>Закрыть</button></div><p className="muted">Всего записей: {total}</p><button className="secondary" disabled={busy} onClick={() => void load()}>{busy ? 'Обновляю…' : 'Обновить'}</button>{error && <ErrorNotice message={error} />}{busy ? <p className="muted">Загрузка журнала…</p> : items.length === 0 && !error ? <p className="muted">Записей пока нет.</p> : <div className="table-wrap"><table><thead><tr><th>Время</th><th>Пользователь</th><th>Действие</th><th>Сущность</th><th>ID</th><th>Корреляция / изменения</th></tr></thead><tbody>{items.map(item => <tr key={item.id}><td>{new Date(item.occurred_at).toLocaleString('ru-RU')}</td><td>{item.actor_name || item.actor_user_id || '—'}</td><td>{item.action}</td><td>{item.entity_name}</td><td>{item.entity_id ?? '—'}</td><td>{item.correlation_id ?? '—'}<AuditEntryDetails itemID={item.id} /></td></tr>)}</tbody></table></div>}{maxPage > 1 && <div className="actions"><button className="secondary" disabled={busy || page <= 1} onClick={() => void load(page - 1)}>Предыдущая</button><span className="muted">Страница {page} из {maxPage}</span><button className="secondary" disabled={busy || page >= maxPage} onClick={() => void load(page + 1)}>Следующая</button></div>}</section></div>;
}

function AuditEntryDetails({ itemID }: { itemID: number }) {
  const [details, setDetails] = useState<{ before: unknown; after: unknown } | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [loaded, setLoaded] = useState(false);
  async function load() {
    setBusy(true);
    setError('');
    try { setDetails(await api<{ before: unknown; after: unknown }>(`/audit/${itemID}`)); setLoaded(true); }
    catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  }
  return <details onToggle={event => { if (event.currentTarget.open && !loaded && !busy) void load(); }}><summary>Изменения</summary>{busy ? <p className="muted">Загружаю…</p> : error ? <ErrorNotice message={error} /> : details && <pre>{JSON.stringify({ до: details.before, после: details.after }, null, 2)}</pre>}</details>;
}

function TemplatesDialog({ user, onClose }: { user: User; onClose: () => void }) {
  const [items, setItems] = useState<Array<{ id: number; template_type: string; version_number: number; file_name: string; is_active: boolean }>>([]); const [file, setFile] = useState<File | null>(null); const [type, setType] = useState('protocol'); const [error, setError] = useState('');
  async function load() { try { setItems((await api<{ items: typeof items }>('/templates')).items); } catch (e) { setError((e as Error).message); } }
  useEffect(() => { load(); }, []);
  async function upload(event: FormEvent) { event.preventDefault(); if (!file) return; try { const form = new FormData(); form.set('file', file); form.set('template_type', type); await api('/templates', { method: 'POST', body: form }); setFile(null); await load(); } catch (e) { setError((e as Error).message); } }
  return <div className="overlay" role="dialog" aria-modal="true" aria-label="Диалог приложения"><section className="panel dialog"><div className="dialog-head"><h2>Шаблоны документов</h2><button className="link" onClick={onClose}>Закрыть</button></div>{user.role === 'admin' && <form className="inline-form" onSubmit={upload}><select value={type} onChange={e => setType(e.target.value)}><option value="protocol">Протокол</option><optgroup label="Дополнительные формы"><option value="appendix_a">Приложение А</option></optgroup></select><input type="file" accept=".docx" onChange={e => setFile(e.target.files?.[0] || null)} /><button>Загрузить версию</button></form>}<ul>{items.map(item => <li key={item.id}>{item.template_type} v{item.version_number}: {item.file_name} {item.is_active && <span className="badge approved">активен</span>}</li>)}</ul>{error && <ErrorNotice message={error} />}</section></div>;
}

function Root() { const [user, setUser] = useState<User | null>(null); const [loading, setLoading] = useState(true); useEffect(() => { api<User>('/me').then(setUser).catch(() => {}).finally(() => setLoading(false)); }, []); if (loading) return <main className="center">Загрузка…</main>; return user ? <App user={user} onLogout={() => setUser(null)} /> : <Login onLogin={setUser} />; }
createRoot(document.getElementById('root')!).render(<Root />);

function RegistryTable({ cards, selectedCardIDs, onToggleCard, onTogglePage, onOpen }: {
  cards: Card[];
  selectedCardIDs: Set<number>;
  onToggleCard: (id: number, checked: boolean) => void;
  onTogglePage: () => void;
  onOpen: (id: number) => void;
}) {
  const selectedOnPage = cards.filter(card => selectedCardIDs.has(card.id)).length;
  const allSelected = cards.length > 0 && selectedOnPage === cards.length;
  return <div className="table-wrap">
    <table>
      <thead><tr>
        <th><input className="registry-checkbox" type="checkbox" aria-label="Выбрать все карточки на странице" aria-checked={selectedOnPage > 0 && !allSelected ? 'mixed' : allSelected} checked={allSelected} onChange={onTogglePage} /></th>
        <th>Номер</th><th>Название</th><th>Тип</th><th>Водоём</th><th>Статус</th><th>Изменено</th>
      </tr></thead>
      <tbody>
        {cards.map(card => <tr key={card.id}>
          <td><input className="registry-checkbox" type="checkbox" aria-label={`Выбрать карточку ${card.card_number}: ${card.title}`} checked={selectedCardIDs.has(card.id)} onChange={event => onToggleCard(card.id, event.currentTarget.checked)} /></td>
          <td>{card.card_number}</td>
          <td><button type="button" className="link" aria-label={`Открыть карточку ${card.card_number}: ${card.title}`} onClick={() => onOpen(card.id)}>{card.title}</button></td>
          <td>{card.research_type}</td><td>{card.water_body}</td>
          <td><span className={`badge ${card.status}`}>{card.status_name}</span></td>
          <td>{new Date(card.updated_at).toLocaleDateString('ru-RU')}</td>
        </tr>)}
        {cards.length === 0 && <tr><td colSpan={7} className="empty">Карточек пока нет</td></tr>}
      </tbody>
    </table>
  </div>;
}

function DocumentBatchPanel({ cardIDs, onClear }: { cardIDs: number[]; onClear: () => void }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [missingFields, setMissingFields] = useState<MissingDocumentPrintField[]>([]);
  const [fieldsOpen, setFieldsOpen] = useState(false);
  const [generated, setGenerated] = useState<GeneratedDocument | null>(null);
  const [fields, setFields] = useState<AppendixPrintFields>({
    'card.year': '', 'card.quarter': '', 'organization.name': '', 'organization.city': '', 'region.name': '',
    'sample.zone': '', 'sample.subzone': '', 'sample.catch_area': '', 'sample.catch_period': '',
  });
  const fieldLabels: Array<{ key: AppendixPrintField; label: string; type?: 'number' }> = [
    { key: 'card.year', label: 'Год отчёта', type: 'number' },
    { key: 'card.quarter', label: 'Квартал', type: 'number' },
    { key: 'organization.name', label: 'Организация' },
    { key: 'organization.city', label: 'Город' },
    { key: 'region.name', label: 'Регион' },
    { key: 'sample.zone', label: 'Зона отбора' },
    { key: 'sample.subzone', label: 'Подзона отбора' },
    { key: 'sample.catch_area', label: 'Место вылова' },
    { key: 'sample.catch_period', label: 'Период вылова' },
  ];
  const fieldNames: Record<string, string> = {
    'card.year': 'Год отчёта', 'card.quarter': 'Квартал', 'organization.name': 'Организация',
    'organization.city': 'Город', 'region.name': 'Регион', 'sample.zone': 'Зона отбора',
    'sample.subzone': 'Подзона отбора', 'sample.catch_area': 'Место вылова',
    'sample.catch_period': 'Период вылова', 'sample.fish_species': 'Вид рыбы', samples: 'Нет проб',
  };
  async function generate(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError('');
    setMissingFields([]);
    try {
      const result = await api<GeneratedDocument>('/documents', {
        method: 'POST',
        body: JSON.stringify({ card_ids: cardIDs, template_type: 'appendix_a', print_fields: fields }),
      });
      setGenerated(result);
    } catch (e) {
      const failure = e as ApiResponseError;
      if (failure.code === 'missing_print_fields') {
        setMissingFields(failure.missing_fields || []);
        setFieldsOpen(true);
      }
      setError(failure.message);
    } finally {
      setBusy(false);
    }
  }
  function updateField(key: AppendixPrintField, value: string) {
    setFields(previous => ({ ...previous, [key]: value }));
    setMissingFields(previous => previous.filter(item => item.field !== key));
    setError('');
  }
  return <section className="document-batch" aria-labelledby="document-batch-title">
    <div className="document-batch-header">
      <div><h2 id="document-batch-title">Приложение А</h2><p className="muted">{cardIDs.length} карточек выбрано · максимум 50</p></div>
      <div className="actions">
        <button type="button" className="secondary" onClick={onClear} disabled={busy}>Снять выделение</button>
        <button type="submit" form="multi-card-document-form" disabled={busy}>{busy ? 'Формирую…' : 'Сформировать DOCX'}</button>
      </div>
    </div>
    <form id="multi-card-document-form" onSubmit={generate}>
      <details className="document-print-fields" open={fieldsOpen} onToggle={event => setFieldsOpen(event.currentTarget.open)}>
        <summary>Поля бланка, если они отсутствуют в карточках</summary>
        <div className="document-print-fields-grid">
          {fieldLabels.map(field => <label key={field.key}>{field.label}
            <input type={field.type || 'text'} min={field.key === 'card.quarter' ? 1 : field.key === 'card.year' ? 1900 : undefined} max={field.key === 'card.quarter' ? 4 : field.key === 'card.year' ? 2100 : undefined} value={fields[field.key]} onChange={event => updateField(field.key, event.target.value)} />
          </label>)}
        </div>
      </details>
    </form>
    {error && <p className="error document-batch-error" role="alert">{error}</p>}
    {missingFields.length > 0 && <div className="error document-batch-error" role="alert">
      <p>Заполните печатные поля выше или исправьте данные отмеченных карточек.</p>
      <ul>{missingFields.map((item, index) => <li key={`${item.field}-${item.card_id || 0}-${index}`}>{fieldNames[item.field] || item.field}{item.card_id ? ` · карточка #${item.card_id}` : ''}</li>)}</ul>
    </div>}
    {generated && <p className="document-batch-result" role="status">Документ {generated.document_number} готов · <a className="button" href={generated.download_url} target="_blank" rel="noopener noreferrer">Скачать DOCX</a></p>}
  </section>;
}
