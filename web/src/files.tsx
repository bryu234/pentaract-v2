import { Fragment, useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Add, ArrowForwardIos, CloudUpload, Search } from '@mui/icons-material'
import { DialogShell, Empty, Feedback, Intro } from '@/components/ui/workspace'
import { api, uploadFile, type NodeItem } from './api'
import { FileRow } from './file-row'
import type { FolderLocation } from './navigation'
import { RecoveryStatus } from './recovery-status'

export function Files({
  parents,
  setParents,
  search,
  setSearch,
}: {
  parents: FolderLocation[]
  setParents: (parents: FolderLocation[]) => void
  search: string
  setSearch: (search: string) => void
}) {
  const parent = parents.at(-1)!
  const [uploadProgress, setUploadProgress] = useState<Record<string, number>>(
    {},
  )
  const [error, setError] = useState('')
  const [folderOpen, setFolderOpen] = useState(false)
  const [folderName, setFolderName] = useState('')
  const [busy, setBusy] = useState(false)
  const listing = useQuery({
    queryKey: ['files', parent.id, search],
    queryFn: () =>
      api<{ items: NodeItem[] }>(
        `/files?${search ? `q=${encodeURIComponent(search)}` : parent.id ? `parent_id=${encodeURIComponent(parent.id)}` : ''}`,
      ),
    refetchInterval: 2000,
  })
  const createFolder = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      await api('/folders', {
        method: 'POST',
        body: JSON.stringify({ name: folderName, parent_id: parent.id }),
      })
      setFolderOpen(false)
      setFolderName('')
      listing.refetch()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const upload = async (files: FileList | null) => {
    for (const file of Array.from(files ?? [])) {
      try {
        setUploadProgress((v) => ({ ...v, [file.name]: 0 }))
        await uploadFile(file, parent.id, (p) =>
          setUploadProgress((v) => ({ ...v, [file.name]: p })),
        )
        listing.refetch()
      } catch (e) {
        setError((e as Error).message)
      } finally {
        setUploadProgress((v) => {
          const next = { ...v }
          delete next[file.name]
          return next
        })
      }
    }
  }
  const picker = (
    <input
      className="file-picker"
      aria-label="Выбрать файлы"
      type="file"
      multiple
      onChange={(e) => {
        upload(e.target.files)
        e.target.value = ''
      }}
    />
  )
  return (
    <section className="page">
      <Intro
        eyebrow="Личное пространство"
        title={parent.name}
        description="Ваши файлы и папки в одном спокойном рабочем пространстве."
        action={
          <div className="file-header-actions">
            <RecoveryStatus />
            <label className="btn btn-primary upload-label">
              <CloudUpload />
              Загрузить файлы{picker}
            </label>
          </div>
        }
      />
      {error && <Feedback onClose={() => setError('')}>{error}</Feedback>}
      <div className="toolbar">
        <label className="search">
          <Search />
          <input
            className="field"
            type="search"
            placeholder="Поиск по имени"
            aria-label="Поиск файлов"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
        </label>
        <button className="btn" onClick={() => setFolderOpen(true)}>
          <Add />
          Новая папка
        </button>
      </div>
      <nav className="breadcrumbs" aria-label="Путь к папке">
        {search
          ? 'Результаты поиска'
          : parents.map((p, i) => (
              <Fragment key={p.id ?? 'root'}>
                {i > 0 && <ArrowForwardIos />}
                <button
                  className="crumb"
                  aria-current={i === parents.length - 1 ? 'page' : undefined}
                  onClick={() => setParents(parents.slice(0, i + 1))}
                >
                  {p.name}
                </button>
              </Fragment>
            ))}
      </nav>
      {Object.entries(uploadProgress).map(([name, value]) => (
        <div className="upload-progress" key={name}>
          <span>
            Загрузка на сервер: {name} · {Math.floor(value * 100)}%
          </span>
          <div className="progress">
            <span style={{ width: `${value * 100}%` }} />
          </div>
        </div>
      ))}
      <div className="panel">
        <div className="panel-head">
          <span className="panel-title">
            {search ? 'Найденные элементы' : 'Содержимое папки'}
          </span>
          <span className="panel-subtitle">
            {listing.data?.items.length ?? 0} элементов
          </span>
        </div>
        {listing.isError ? (
          <Empty
            title="Не удалось загрузить файлы"
            description={(listing.error as Error).message}
          />
        ) : listing.isLoading ? (
          <div className="empty">Загрузка…</div>
        ) : listing.data?.items.length ? (
          <div className="file-list">
            {listing.data.items.map((item) => (
              <FileRow
                key={item.id}
                item={item}
                open={() =>
                  item.kind === 'folder' &&
                  setParents([...parents, { id: item.id, name: item.name }])
                }
                refresh={() => listing.refetch()}
              />
            ))}
          </div>
        ) : (
          <Empty
            title={search ? 'Ничего не найдено' : 'Папка пуста'}
            description={
              search
                ? 'Попробуйте другое название или очистите поиск.'
                : 'Загрузите файл или создайте новую папку.'
            }
            action={
              search ? (
                <button className="btn" onClick={() => setSearch('')}>
                  Очистить поиск
                </button>
              ) : (
                <label className="btn btn-primary upload-label">
                  Загрузить файлы{picker}
                </label>
              )
            }
          />
        )}
      </div>
      {folderOpen && (
        <DialogShell
          title="Новая папка"
          onClose={() => setFolderOpen(false)}
          onSubmit={createFolder}
          submitLabel="Создать"
          disabled={busy}
        >
          <label className="field-label" htmlFor="folder-name">
            Название
          </label>
          <input
            autoFocus
            className="field"
            id="folder-name"
            value={folderName}
            onChange={(e) => setFolderName(e.target.value)}
            required
            maxLength={100}
          />
        </DialogShell>
      )}
    </section>
  )
}
