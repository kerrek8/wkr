import { FormEvent, useState } from 'react';

type Attachment = { id: number; file_name: string; file_size_bytes: number };
type Source = { id: string; attachment_id?: number; generated_document_id?: number; chunk_number: number; text: string };
type Answer = { answer: string; sources: Source[]; warnings: string[] };
type API = <T>(url: string, init?: RequestInit) => Promise<T>;

export function CardAI({ cardID, attachments, api }: { cardID: number; attachments: Attachment[]; api: API }) {
  const [processing, setProcessing] = useState<number | null>(null);
  const [processingMessage, setProcessingMessage] = useState('');
  const [query, setQuery] = useState('');
  const [answer, setAnswer] = useState<Answer | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  async function process(item: Attachment) {
    setProcessing(item.id); setProcessingMessage('');
    try {
      await api(`/research-cards/${cardID}/attachments/${item.id}/process`, { method: 'POST' });
      setProcessingMessage(`Обработка «${item.file_name}» завершена. Повторный запуск обновит индекс.`);
    } catch (e) {
      setProcessingMessage(`Не удалось обработать «${item.file_name}»: ${(e as Error).message}`);
    } finally { setProcessing(null); }
  }

  async function search(event: FormEvent) {
    event.preventDefault();
    if (!query.trim()) return;
    setBusy(true); setError(''); setAnswer(null);
    try {
      setAnswer(await api<Answer>('/ai/rag-search', { method: 'POST', body: JSON.stringify({ query: query.trim(), research_card_id: cardID }) }));
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  }

  return <>
    <h3>Вложения</h3>
    {attachments.length ? <ul className="ai-attachments">{attachments.map(item => <li key={item.id}><div><a href={`/api/v1/attachments/${item.id}`}>{item.file_name}</a> <span className="muted">({Math.ceil(item.file_size_bytes / 1024)} КБ)</span></div><button className="secondary" disabled={processing !== null} onClick={() => process(item)}>{processing === item.id ? 'Обработка…' : 'Обработать для AI'}</button></li>)}</ul> : <p className="muted">Вложений нет.</p>}
    {processingMessage && <p role="status">{processingMessage}</p>}
    <section className="ai-question"><h3>Вопрос по материалам карточки</h3><p className="muted">Поиск использует обработанные текстовые вложения. Ответ необходимо проверить по источникам.</p><form className="inline-form" onSubmit={search}><label>Вопрос<input value={query} onChange={e => setQuery(e.target.value)} required /></label><button className="secondary" disabled={busy}>{busy ? 'Ищу…' : 'Найти ответ'}</button></form>{error && <p className="error" role="alert">{error}</p>}{answer && (answer.sources.length === 0 ? <p>Подтверждённые источники не найдены.</p> : <div className="result"><h3>Ответ AI</h3><p>{answer.answer}</p><h3>Источники</h3><ul>{answer.sources.map(source => <li key={source.id}>{source.attachment_id ? <a href={`/api/v1/attachments/${source.attachment_id}`}>Вложение</a> : source.generated_document_id ? <a href={`/api/v1/documents/${source.generated_document_id}`}>Документ</a> : 'Источник'} — фрагмент {source.chunk_number + 1}<p>{source.text}</p></li>)}</ul></div>)}</section>
  </>;
}
