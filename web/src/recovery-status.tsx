import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  CloudDoneOutlined,
  PauseCircleOutline,
  Sync,
  SyncProblemOutlined,
} from '@mui/icons-material'
import { api } from './api'

export function RecoveryStatus() {
  const [open, setOpen] = useState(false)
  const status = useQuery({
    queryKey: ['recovery-status'],
    queryFn: () =>
      api<{
        revision: number
        published_revision: number
        published_at: string | null
        error: string | null
        paused: boolean
      }>('/recovery/status'),
    refetchInterval: 3000,
  })
  const s = status.data
  const state =
    status.isError || s?.error
      ? 'error'
      : s?.paused
        ? 'paused'
        : !s || s.revision !== s.published_revision
          ? 'syncing'
          : 'saved'
  const label =
    state === 'error'
      ? 'Ошибка синхронизации'
      : state === 'paused'
        ? 'Хранилище доступно только для чтения'
        : state === 'syncing'
          ? 'Синхронизация с Telegram'
          : 'Синхронизировано с Telegram'
  const detail =
    state === 'saved' && s?.published_at
      ? `Последнее сохранение: ${new Date(s.published_at).toLocaleString()}`
      : state === 'error'
        ? 'Не удалось сохранить каталог. Повторяем попытку автоматически.'
        : state === 'paused'
          ? 'Для включения записи выполните recovery-resume.'
          : 'Сохраняем изменения каталога в Telegram.'
  return (
    <div
      className={`sync-indicator sync-${state}`}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget)) setOpen(false)
      }}
      onKeyDown={(e) => {
        if (e.key === 'Escape') setOpen(false)
      }}
    >
      <button
        type="button"
        className="icon-btn"
        aria-label={label}
        title={`${label}. ${detail}`}
        aria-expanded={open}
        aria-busy={state === 'syncing'}
        onClick={() => setOpen((v) => !v)}
      >
        {state === 'error' ? (
          <SyncProblemOutlined />
        ) : state === 'paused' ? (
          <PauseCircleOutline />
        ) : state === 'syncing' ? (
          <Sync className="sync-spinning" />
        ) : (
          <CloudDoneOutlined />
        )}
      </button>
      {open && (
        <div className="sync-details" role="status">
          <strong>{label}</strong>
          <span>{detail}</span>
        </div>
      )}
    </div>
  )
}
