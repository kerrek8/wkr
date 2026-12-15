import { FormEvent, useEffect, useRef, useState } from 'react';
import { ErrorNotice } from './ErrorNotice';

type AISource = {
  id: string;
  rank?: number;
  title?: string;
  research_card_id?: number;
  generated_document_id?: number | null;
  chunk_number: number;
  text: string;
};
type AIRetrievalResult = {
  status: 'succeeded' | 'failed';
  request_id: number;
  pipeline_version: string;
  model: string;
  sources: AISource[];
  warnings: string[];
  provenance: { source_ids: string[]; retrieval_pipeline_version: string };
  code?: string;
};
type AIRAGResult = {
  status: 'succeeded' | 'failed';
  request_id: number;
  pipeline_version: string;
  model: string;
  answer: string;
  sources: AISource[];
  warnings: string[];
  provenance: { source_ids: string[] };
  code?: string;
};
type ApiError = Error & { code?: string; status?: number };
type Props = {
  api: <T>(url: string, init?: RequestInit) => Promise<T>;
  onOpenCard: (id: number) => Promise<void>;
  onClose: () => void;
  revision: number;
};

export function MaterialsSearch({ api, onOpenCard, onClose, revision }: Props) {
  const [query, setQuery] = useState('');
  const [retrieval, setRetrieval] = useState<AIRetrievalResult | null>(null);
  const [answer, setAnswer] = useState<AIRAGResult | null>(null);
  const [busy, setBusy] = useState<'retrieve' | 'answer' | null>(null);
  const [status, setStatus] = useState('');
  const [error, setError] = useState('');
  const controller = useRef<AbortController | null>(null);
  const requestNumber = useRef(0);
  const previousRevision = useRef(revision);

  function cancelRequest() {
    requestNumber.current += 1;
    controller.current?.abort();
    controller.current = null;
    setBusy(null);
  }
  useEffect(() => () => { requestNumber.current += 1; controller.current?.abort(); }, []);
  useEffect(() => {
    if (previousRevision.current === revision) return;
    previousRevision.current = revision;
    cancelRequest();
    setRetrieval(null);
    setAnswer(null);
    setError('');
    setStatus('Данные карточек изменились. Повторите поиск.');
  }, [revision]);
  function updateQuery(value: string) {
    if (value !== query) {
      cancelRequest();
      setRetrieval(null);
      setAnswer(null);
      setStatus('');
      setError('');
      setQuery(value);
    }
  }
  function sourceWarning(warnings: string[], code?: string) {
    if (code === 'no_verified_sources' || warnings.includes('no_verified_sources')) return 'Подходящих материалов не найдено';
    if (warnings.includes('stale_index')) return 'Часть карточек изменилась. Обновите их индекс';
    return '';
  }
  function limitedWarning(warnings: string[]) {
    return warnings.includes('source_context_limited') ? 'В ответ вошла только часть материалов' : '';
  }
  async function findMaterials(event: FormEvent) {
    event.preventDefault();
    const normalized = query.trim();
    if (!normalized || normalized.length > 10000) {
      setError(normalized ? 'Вопрос должен содержать не более 10 000 символов' : 'Введите вопрос по материалам');
      return;
    }
    cancelRequest();
    const current = ++requestNumber.current;
    const abort = new AbortController();
    controller.current = abort;
    setBusy('retrieve'); setError(''); setStatus('Ищем фрагменты в доступных материалах…');
    setRetrieval(null); setAnswer(null);
    try {
      const result = await api<AIRetrievalResult>('/ai/retrieve', {
        method: 'POST', body: JSON.stringify({ query: normalized }), signal: abort.signal,
      });
      if (requestNumber.current !== current) return;
      if (result.code === 'no_verified_sources' || result.warnings?.includes('no_verified_sources') || result.sources.length === 0) {
        setRetrieval({ ...result, sources: [] });
        setStatus('Подходящих материалов не найдено');
        return;
      }
      setRetrieval(result);
      setStatus(sourceWarning(result.warnings || [], result.code) || `Найденные фрагменты: ${result.sources.length}`);
    } catch (reason) {
      if (requestNumber.current !== current || (reason as Error).name === 'AbortError') return;
      const failure = reason as ApiError;
      setError(failure.message || 'Не удалось найти материалы. Повторите попытку.');
      setStatus('');
    } finally {
      if (requestNumber.current === current) { setBusy(null); controller.current = null; }
    }
  }
  async function getAnswer() {
    if (!retrieval || busy) return;
    const normalized = query.trim();
    if (!normalized || normalized.length > 10000) return;
    cancelRequest();
    const current = ++requestNumber.current;
    const abort = new AbortController();
    controller.current = abort;
    setBusy('answer'); setError(''); setAnswer(null); setStatus('Формируем ответ по проверенным источникам…');
    try {
      const result = await api<AIRAGResult>('/ai/rag-search', {
        method: 'POST', body: JSON.stringify({ query: normalized }), signal: abort.signal,
      });
      if (requestNumber.current !== current) return;
      if (result.code === 'no_verified_sources' || result.warnings?.includes('no_verified_sources') || result.sources.length === 0) {
        setRetrieval(null);
        setAnswer(null);
        setStatus('Подходящих материалов не найдено');
        return;
      }
      setAnswer(result);
      setStatus([sourceWarning(result.warnings || [], result.code), limitedWarning(result.warnings || [])].filter(Boolean).join('. '));
    } catch (reason) {
      if (requestNumber.current !== current || (reason as Error).name === 'AbortError') return;
      const failure = reason as ApiError;
      if (failure.status === 403 || failure.status === 404) {
        setRetrieval(null); setAnswer(null);
        setError('Доступ к материалам изменился. Найдите материалы повторно.');
      } else {
        setError(failure.message || 'Не удалось получить ответ. Предварительная выдача сохранена — повторите попытку.');
      }
      setStatus('');
    } finally {
      if (requestNumber.current === current) { setBusy(null); controller.current = null; }
    }
  }
  async function openSource(id: number) {
    try {
      await onOpenCard(id);
    } catch (reason) {
      const failure = reason as ApiError;
      if (failure.status === 401) return;
      if (failure.status === 403 || failure.status === 404) {
        setRetrieval(null); setAnswer(null);
        setError('Доступ к карточке изменился. Результаты поиска очищены.');
      } else setError(failure.message || 'Не удалось открыть карточку.');
    }
  }
  const ragWarnings = answer ? [sourceWarning(answer.warnings || [], answer.code), limitedWarning(answer.warnings || [])].filter(Boolean) : [];
  return <section className="materials-search" aria-busy={busy !== null}>
    <div className="toolbar materials-toolbar">
      <div><h1>Поиск по материалам</h1><p className="muted">Поиск работает по доступным карточкам, добавленным в индекс</p></div>
      <button type="button" className="secondary" onClick={onClose}>К реестру</button>
    </div>
    <form className="materials-question" onSubmit={findMaterials}>
      <label htmlFor="materials-query">Вопрос по материалам</label>
      <textarea id="materials-query" value={query} onChange={event => updateQuery(event.target.value)} placeholder="Например: Сколько экземпляров обследовано в контрольной пробе?" />
      <div className="materials-controls"><span className="muted">{query.length} / 10 000</span><button type="submit" disabled={busy !== null}>{busy === 'retrieve' ? 'Ищу материалы…' : 'Найти материалы'}</button></div>
    </form>
    {status && <p className="materials-status" role="status" aria-live="polite">{status}</p>}
    {error && <ErrorNotice message={error} className="banner" />}
    {retrieval && retrieval.sources.length > 0 && <section className="materials-result" aria-labelledby="retrieval-heading">
      <h2 id="retrieval-heading">Найденные фрагменты</h2>
      <SourceList sources={retrieval.sources} onOpen={openSource} />
      <button type="button" className="primary-action" onClick={getAnswer} disabled={busy !== null}>{busy === 'answer' ? 'Получаю ответ…' : 'Получить ответ'}</button>
    </section>}
    {answer && <section className="materials-answer" aria-labelledby="answer-heading">
      <h2 id="answer-heading">Ответ</h2>
      <p className="materials-answer-note">Ответ ИИ. Сверьте с источниками</p>
      {answer.answer && <p className="materials-answer-text">{answer.answer}</p>}
      {ragWarnings.map(message => <p className="materials-status" role="status" key={message}>{message}</p>)}
      <h3>Источники ответа</h3>
      <SourceList sources={answer.sources} onOpen={openSource} />
    </section>}
  </section>;
}

function SourceList({ sources, onOpen }: {
  sources: AISource[];
  onOpen: (id: number) => Promise<void>;
}) {
  return <ol className="materials-sources">{sources.map(source => <li key={source.id}>
    <div className="materials-source-heading"><strong>{source.title || `Карточка №${source.research_card_id ?? '—'}`}</strong><span>Фрагмент {source.chunk_number}</span></div>
    <details><summary>Показать фрагмент</summary><p>{source.text}</p></details>
    <div className="materials-source-actions">
      {source.research_card_id != null && <button type="button" className="link" onClick={() => void onOpen(source.research_card_id!)}>Открыть карточку</button>}
      {source.generated_document_id != null && <a className="button secondary file-button" href={`/api/v1/documents/${source.generated_document_id}`} download>Скачать документ-источник</a>}
    </div>
  </li>)}</ol>;
}
