import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api, formatBytes } from './api'
type Share = {
  id: string
  url: string
  expires_at: string
  one_time: boolean
  status: string
}
export function ShareDialog({ id, close }: { id: string; close: () => void }) {
  const [ttl, setTTL] = useState(86400),
    [once, setOnce] = useState(true),
    [error, setError] = useState(''),
    [busy, setBusy] = useState(false)
  const list = useQuery({
    queryKey: ['shares', id],
    queryFn: () => api<{ items: Share[] }>(`/files/${id}/shares`),
    refetchInterval: 5000,
  })
  async function create() {
    setBusy(true)
    setError('')
    try {
      await api(`/files/${id}/shares`, {
        method: 'POST',
        body: JSON.stringify({ ttl_seconds: ttl, one_time: once }),
      })
      await list.refetch()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  async function copy(url: string) {
    try {
      await navigator.clipboard.writeText(url)
      setError('Ссылка скопирована')
    } catch {
      setError('Не удалось скопировать — выделите ссылку вручную')
    }
  }
  async function revoke(s: Share) {
    try {
      await api(`/shares/${s.id}`, { method: 'DELETE' })
      await list.refetch()
    } catch (e) {
      setError((e as Error).message)
    }
  }
  return (
    <div className="dialog-backdrop">
      <div
        className="dialog"
        role="dialog"
        aria-modal="true"
        aria-label="Поделиться файлом"
      >
        <div className="dialog-head">
          <h2>Поделиться файлом</h2>
          <button className="btn" onClick={close}>
            Закрыть
          </button>
        </div>
        <label className="field-label">
          Срок действия
          <select
            className="field"
            value={ttl}
            onChange={(e) => setTTL(Number(e.target.value))}
          >
            {[
              [900, '15 минут'],
              [3600, 'Час'],
              [86400, 'Сутки'],
              [604800, '7 дней'],
            ].map(([v, l]) => (
              <option key={v} value={v}>
                {l}
              </option>
            ))}
          </select>
        </label>
        <label className="checkbox-row">
          <input
            type="checkbox"
            checked={once}
            onChange={(e) => setOnce(e.target.checked)}
          />
          Одноразовая
        </label>
        <p>
          Одноразовая ссылка расходуется при запуске скачивания. При обрыве
          понадобится новая.
        </p>
        <button className="btn btn-primary" disabled={busy} onClick={create}>
          Создать ссылку
        </button>
        {error && <p role="status">{error}</p>}
        {list.isError && <p role="alert">Не удалось загрузить ссылки</p>}
        <div style={{ maxHeight: '40vh', overflow: 'auto' }}>
          {list.data?.items.map((s) => (
            <div key={s.id} style={{ marginTop: 20 }}>
              <p>
                {s.one_time ? 'Одноразовая' : 'Временная'} ·{' '}
                {new Date(s.expires_at).toLocaleString()} ·{' '}
                {
                  {
                    active: 'Действует',
                    expired: 'Истекла',
                    used: 'Использована',
                    revoked: 'Отозвана',
                  }[s.status]
                }
              </p>
              {s.url && (
                <>
                  <input
                    className="field"
                    aria-label="Ссылка"
                    readOnly
                    value={s.url}
                  />
                  <button className="btn" onClick={() => copy(s.url)}>
                    Копировать
                  </button>
                  <button className="btn" onClick={() => revoke(s)}>
                    Отозвать
                  </button>
                </>
              )}
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}
export function SharedFilePage() {
  const [token] = useState(() => location.hash.slice(1)),
    [started, setStarted] = useState(false)
  const info = useQuery({
    queryKey: ['public-share', token],
    queryFn: async () => {
      const r = await fetch('/api/v1/public/shares/info', {
        headers: { Authorization: `Bearer ${token}` },
        credentials: 'omit',
      })
      if (!r.ok)
        throw new Error('Ссылка недоступна, истекла или уже использована')
      return r.json() as Promise<{
        name: string
        size: number
        one_time: boolean
        expires_at: string
      }>
    },
    retry: false,
  })
  return (
    <main className="page" style={{ maxWidth: 650, margin: '60px auto' }}>
      <h1>Pentaract</h1>
      {info.isPending ? (
        <p>Проверка ссылки…</p>
      ) : info.isError ? (
        <p role="alert">{info.error.message}</p>
      ) : (
        <>
          <h2>{info.data.name}</h2>
          <p>
            {formatBytes(info.data.size)} · До{' '}
            {new Date(info.data.expires_at).toLocaleString()}
          </p>
          {info.data.one_time && (
            <p>
              Одноразовая ссылка. После запуска скачивания повторить его будет
              нельзя, даже при обрыве соединения.
            </p>
          )}
          <form
            method="POST"
            action="/api/v1/public/shares/download"
            onSubmit={() => setStarted(true)}
          >
            <input type="hidden" name="token" value={token} />
            <button
              className="btn btn-primary"
              disabled={started && info.data.one_time}
            >
              Скачать
            </button>
          </form>
          {started && (
            <p>
              Запрос скачивания отправлен.
              {info.data.one_time
                ? ' Для повторной попытки запросите новую ссылку.'
                : ''}
            </p>
          )}
        </>
      )}
    </main>
  )
}
