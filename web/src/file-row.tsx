import { useState, type FormEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  DeleteOutline,
  Download,
  DriveFileMoveOutlined,
  FolderOutlined,
  InsertDriveFileOutlined,
  ShareOutlined,
} from '@mui/icons-material'
import { DialogShell, Feedback } from '@/components/ui/workspace'
import { api, formatBytes, progressPercent, type NodeItem } from './api'
import { ShareDialog } from './shares'

export function FileRow({
  item,
  open,
  refresh,
}: {
  item: NodeItem
  open: () => void
  refresh: () => void
}) {
  const queryClient = useQueryClient()
  const [shareOpen, setShareOpen] = useState(false)
  const [moveOpen, setMoveOpen] = useState(false)
  const [renameOpen, setRenameOpen] = useState(false)
  const [name, setName] = useState(item.name)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const run = async (action: () => Promise<unknown>) => {
    setBusy(true)
    try {
      setError('')
      await action()
      refresh()
      return true
    } catch (e) {
      setError((e as Error).message)
      return false
    } finally {
      setBusy(false)
    }
  }
  const rename = async (e: FormEvent) => {
    e.preventDefault()
    if (
      await run(() =>
        api(`/files/${item.id}`, {
          method: 'PATCH',
          body: JSON.stringify({ name }),
        }),
      )
    )
      setRenameOpen(false)
  }
  const remove = () => {
    if (confirm(`Переместить «${item.name}» в корзину?`))
      run(() => api(`/files/${item.id}`, { method: 'DELETE' }))
  }
  const active = item.state === 'uploading' || item.state === 'processing'
  const progress = item.progress_bytes ?? 0
  const stateLabel =
    item.state === 'uploading'
      ? 'На сервере'
      : item.state === 'processing'
        ? 'В Telegram'
        : item.state === 'queued'
          ? 'В очереди'
          : item.state === 'failed'
            ? 'Ошибка'
            : item.state === 'syncing'
              ? 'Сохранение каталога'
              : 'Готово'
  return (
    <div className="file-row">
      <div className="file-main">
        <span className={`file-icon ${item.kind === 'folder' ? 'folder' : ''}`}>
          {item.kind === 'folder' ? (
            <FolderOutlined />
          ) : (
            <InsertDriveFileOutlined />
          )}
        </span>
        <span className="file-content">
          <button
            className="file-name od-truncate"
            onClick={item.kind === 'folder' ? open : () => setRenameOpen(true)}
            title={item.name}
          >
            {item.name}
          </button>
          <span className="file-meta">
            {item.kind === 'folder'
              ? `${item.file_count ?? 0} файлов · ${formatBytes(item.total_size ?? 0)}`
              : `${formatBytes(item.size)} · ${stateLabel}`}
          </span>
          {active && (
            <>
              <span className="file-meta">
                {item.state === 'uploading'
                  ? 'Загрузка на сервер'
                  : 'Отправка в Telegram'}{' '}
                · {formatBytes(progress)} из {formatBytes(item.size)} ·{' '}
                {progressPercent(progress, item.size)}%. Не останавливайте
                сервер.
              </span>
              <div className="progress">
                <span
                  style={{ width: `${progressPercent(progress, item.size)}%` }}
                />
              </div>
            </>
          )}
          {item.state === 'queued' && (
            <span className="file-meta">
              Ожидает отправки в Telegram. Не останавливайте сервер.
            </span>
          )}
          {item.error && <span className="field-error">{item.error}</span>}
          {error && <span className="field-error">{error}</span>}
        </span>
      </div>
      <span className="file-size">
        {item.kind === 'folder' ? '—' : formatBytes(item.size)}
      </span>
      <span className="file-date">
        {new Date(item.created_at).toLocaleDateString('ru-RU', {
          day: 'numeric',
          month: 'short',
        })}
      </span>
      <div className="file-actions">
        {item.kind === 'file' && item.state === 'ready' && (
          <>
            <button
              className="icon-btn"
              title="Поделиться"
              aria-label={`Поделиться ${item.name}`}
              onClick={() => setShareOpen(true)}
            >
              <ShareOutlined />
            </button>
            <button
              className="icon-btn"
              title="Переместить"
              aria-label={`Переместить ${item.name}`}
              onClick={() => setMoveOpen(true)}
            >
              <DriveFileMoveOutlined />
            </button>
            <a
              className="icon-btn"
              title="Скачать"
              aria-label={`Скачать ${item.name}`}
              href={`/api/v1/files/${item.id}/download`}
            >
              <Download />
            </a>
          </>
        )}
        {item.kind === 'folder' && (
          <a
            className="icon-btn"
            title="Скачать папку ZIP-архивом"
            aria-label={`Скачать папку ${item.name}`}
            href={`/api/v1/files/${item.id}/download`}
          >
            <Download />
          </a>
        )}
        {item.kind === 'folder' && (
          <button
            className="icon-btn"
            title="Переименовать"
            aria-label={`Переименовать ${item.name}`}
            onClick={() => setRenameOpen(true)}
          >
            •••
          </button>
        )}
        <button
          className="icon-btn"
          title="В корзину"
          aria-label={`В корзину ${item.name}`}
          onClick={remove}
          disabled={busy}
        >
          <DeleteOutline />
        </button>
      </div>
      {shareOpen && (
        <ShareDialog id={item.id} close={() => setShareOpen(false)} />
      )}{' '}
      {moveOpen && (
        <MoveFileDialog
          item={item}
          onClose={() => setMoveOpen(false)}
          onMoved={() => {
            setMoveOpen(false)
            refresh()
            queryClient.invalidateQueries({ queryKey: ['files'] })
          }}
        />
      )}
      {renameOpen && (
        <DialogShell
          title="Переименовать"
          onClose={() => setRenameOpen(false)}
          onSubmit={rename}
          submitLabel="Сохранить"
          disabled={busy}
        >
          {error && <Feedback>{error}</Feedback>}
          <label className="field-label" htmlFor={`rename-${item.id}`}>
            Название
          </label>
          <input
            className="field"
            id={`rename-${item.id}`}
            value={name}
            onChange={(e) => setName(e.target.value)}
            required
            maxLength={100}
          />
        </DialogShell>
      )}
    </div>
  )
}

function MoveFileDialog({
  item,
  onClose,
  onMoved,
}: {
  item: NodeItem
  onClose: () => void
  onMoved: () => void
}) {
  const [destination, setDestination] = useState(item.parent_id ?? '')
  const [error, setError] = useState('')
  const [moving, setMoving] = useState(false)
  const folders = useQuery({
    queryKey: ['folders'],
    queryFn: () => api<{ items: { id: string; path: string }[] }>('/folders'),
  })
  const move = async (e: FormEvent) => {
    e.preventDefault()
    setMoving(true)
    setError('')
    try {
      await api(`/files/${item.id}/move`, {
        method: 'POST',
        body: JSON.stringify({ parent_id: destination || null }),
      })
      onMoved()
    } catch (e) {
      setError((e as Error).message)
      setMoving(false)
    }
  }
  return (
    <DialogShell
      title={`Переместить «${item.name}»`}
      onClose={onClose}
      onSubmit={move}
      submitLabel="Переместить"
      disabled={
        folders.isLoading ||
        folders.isError ||
        moving ||
        destination === (item.parent_id ?? '')
      }
    >
      {error && <Feedback>{error}</Feedback>}
      {folders.isError && <Feedback>Не удалось загрузить папки.</Feedback>}
      <label className="field-label" htmlFor="destination">
        Назначение
      </label>
      <select
        className="field"
        id="destination"
        value={destination}
        onChange={(e) => setDestination(e.target.value)}
        disabled={folders.isLoading || folders.isError || moving}
      >
        <option value="">Все файлы</option>
        {folders.data?.items.map((folder) => (
          <option key={folder.id} value={folder.id}>
            {folder.path}
          </option>
        ))}
      </select>
    </DialogShell>
  )
}
