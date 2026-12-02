import { useEffect, useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ShieldOutlined } from '@mui/icons-material'
import { Feedback, Intro } from '@/components/ui/workspace'
import { api } from './api'
import { RecoveryStatus } from './recovery-status'

type TelegramConfig = {
  configured: boolean
  storage_name?: string
  chat_id?: number
  bot_username?: string
}

export function TelegramSettings() {
  const settings = useQuery({
    queryKey: ['telegram-settings'],
    queryFn: () => api<TelegramConfig>('/settings/telegram'),
  })
  const [name, setName] = useState('')
  const [chatID, setChatID] = useState('')
  const [token, setToken] = useState('')
  const [logout, setLogout] = useState(false)
  const [message, setMessage] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (settings.data) {
      setName(settings.data.storage_name ?? '')
      setChatID(settings.data.chat_id ? String(settings.data.chat_id) : '')
    }
  }, [settings.data])
  const save = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      await api('/settings/telegram', {
        method: 'PUT',
        body: JSON.stringify({
          storage_name: name,
          chat_id: Number(chatID),
          bot_token: token,
          logout_cloud: logout,
        }),
      })
      setToken('')
      setMessage('Хранилище Telegram проверено и сохранено.')
      settings.refetch()
    } catch (e) {
      setMessage((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className="page">
      <Intro
        eyebrow="Подключение"
        title="Настройки Telegram"
        description="Параметры хранилища и состояние соединения в одном месте."
        action={<RecoveryStatus />}
      />
      {settings.isError && (
        <Feedback>Не удалось загрузить настройки Telegram.</Feedback>
      )}
      <div className="settings-layout">
        <div className="panel settings-card">
          <div className="settings-heading">
            <div>
              <h2>Хранилище</h2>
              <p>Укажите канал и токен бота для проверки соединения.</p>
            </div>
            <span className="tag">
              {settings.data?.configured ? 'ПОДКЛЮЧЕНО' : 'НЕ НАСТРОЕНО'}
            </span>
          </div>
          {settings.data?.configured && (
            <Feedback>Подключено к @{settings.data.bot_username}</Feedback>
          )}
          <form className="form-grid" onSubmit={save}>
            <div>
              <label className="field-label" htmlFor="storage-name">
                Название хранилища
              </label>
              <input
                className="field"
                id="storage-name"
                value={name}
                onChange={(e) => setName(e.target.value)}
                required
              />
            </div>
            <div>
              <label className="field-label" htmlFor="chat-id">
                ID канала
              </label>
              <input
                className="field"
                id="chat-id"
                inputMode="numeric"
                placeholder="-100…"
                value={chatID}
                onChange={(e) => setChatID(e.target.value)}
                required
              />
              <span className="form-help">
                Отрицательный ID канала Telegram.
              </span>
            </div>
            <div>
              <label className="field-label" htmlFor="bot-token">
                Токен бота
              </label>
              <input
                className="field"
                id="bot-token"
                type="password"
                autoComplete="off"
                value={token}
                onChange={(e) => setToken(e.target.value)}
                required
              />
            </div>
            <label className="checkbox-row">
              <input
                type="checkbox"
                checked={logout}
                onChange={(e) => setLogout(e.target.checked)}
              />
              Завершить облачную сессию бота перед локальным подключением
            </label>
            <div className="settings-actions">
              <button className="btn btn-primary" disabled={busy}>
                Проверить и сохранить
              </button>
            </div>
            {message && <Feedback>{message}</Feedback>}
          </form>
        </div>
        <aside className="settings-note">
          <ShieldOutlined />
          <h3>Подключение Telegram</h3>
          <p>
            Параметры проверяются приложением при сохранении. Токен не
            отображается после отправки.
          </p>
        </aside>
      </div>
    </section>
  )
}
