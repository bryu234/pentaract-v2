import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  FolderOutlined,
  InsertDriveFileOutlined,
  Restore,
} from '@mui/icons-material'
import { Empty, Feedback, Intro } from '@/components/ui/workspace'
import { api, formatBytes, type NodeItem } from './api'

export function Trash() {
  const queryClient = useQueryClient()
  const listing = useQuery({
    queryKey: ['trash'],
    queryFn: () => api<{ items: NodeItem[] }>('/trash'),
  })
  const [error, setError] = useState('')
  const restore = async (id: string) => {
    try {
      setError('')
      await api(`/files/${id}/restore`, { method: 'POST' })
      listing.refetch()
      queryClient.invalidateQueries({ queryKey: ['files'] })
    } catch (e) {
      setError((e as Error).message)
    }
  }
  return (
    <section className="page">
      <Intro
        eyebrow="Управление файлами"
        title="Корзина"
        description="Удалённые файлы и папки хранятся 3 дня, затем удаляются из корзины автоматически."
      />
      {error && <Feedback>{error}</Feedback>}
      <div className="panel">
        <div className="panel-head">
          <span className="panel-title">Удалённые элементы</span>
          <span className="panel-subtitle">
            {listing.data?.items.length ?? 0} элементов
          </span>
        </div>
        {listing.isError ? (
          <Empty
            title="Не удалось загрузить корзину"
            description={(listing.error as Error).message}
          />
        ) : listing.isLoading ? (
          <div className="empty">Загрузка…</div>
        ) : listing.data?.items.length ? (
          listing.data.items.map((item) => (
            <div className="file-row" key={item.id}>
              <div className="file-main">
                <span
                  className={`file-icon ${item.kind === 'folder' ? 'folder' : ''}`}
                >
                  {item.kind === 'folder' ? (
                    <FolderOutlined />
                  ) : (
                    <InsertDriveFileOutlined />
                  )}
                </span>
                <span className="file-content">
                  <strong className="file-name">{item.name}</strong>
                  <span className="file-meta">
                    {item.purge_after
                      ? `Удалится ${new Date(item.purge_after).toLocaleString('ru-RU')}`
                      : 'Удалённый элемент'}
                  </span>
                </span>
              </div>
              <span className="file-size">
                {item.kind === 'folder' ? '—' : formatBytes(item.size)}
              </span>
              <span className="file-date" />
              <div className="file-actions">
                <button
                  className="icon-btn"
                  aria-label={`Восстановить ${item.name}`}
                  title="Восстановить"
                  onClick={() => restore(item.id)}
                >
                  <Restore />
                </button>
              </div>
            </div>
          ))
        ) : (
          <Empty
            title="Корзина пуста"
            description="Удалённые файлы и папки появятся здесь."
          />
        )}
      </div>
    </section>
  )
}
