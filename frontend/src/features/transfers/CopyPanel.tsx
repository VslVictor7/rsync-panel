import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import type { SubmitEvent } from 'react'
import { getCurrentJobQueryKey, useBrowse, useCurrentJob, useStartCopy } from '../../generated/api'
import type { Request } from '../../generated/api'
import { FolderPicker } from './FolderPicker'
import { errorMessage } from './errorMessage'

type Navigation = Pick<Request, 'mode' | 'source' | 'destination'>
const navigationKey = 'rsync-panel.navigation'
const initialNavigation: Navigation = { mode: 'folder', source: '.', destination: '.' }

function restoreNavigation(): Navigation {
  try {
    const saved = localStorage.getItem(navigationKey)
    if (saved) {
      const data: Partial<Navigation> | null = JSON.parse(saved)
      if (data && (data.mode === 'folder' || data.mode === 'files') &&
        typeof data.source === 'string' && data.source &&
        typeof data.destination === 'string' && data.destination) {
        return { mode: data.mode, source: data.source, destination: data.destination }
      }
    }
  } catch {
    // Storage can be disabled or contain an invalid value.
  }
  return initialNavigation
}

export function CopyPanel() {
  const [navigation, setNavigation] = useState(restoreNavigation)
  const { mode, source, destination } = navigation
  const [files, setFiles] = useState<string[]>([])
  const [newFolder, setNewFolder] = useState('')
  const sourceListing = useBrowse({ side: 'source', path: source })
  const destinationListing = useBrowse({ side: 'destination', path: destination })
  const queryClient = useQueryClient()
  const current = useCurrentJob({
    query: { refetchInterval: (query) => query.state.data?.job?.state === 'running' ? 1000 : 5000 },
  })
  const copy = useStartCopy({
    mutation: {
      onSuccess: async () => {
        await queryClient.invalidateQueries({ queryKey: getCurrentJobQueryKey() })
      },
    },
  })
  const job = current.data?.job
  const sourceFolder = source === '.' ? '' : source.split('/').at(-1)
  const subfolder = mode === 'folder' ? sourceFolder : newFolder
  const target = ['Mídia', destination === '.' ? '' : destination, subfolder].filter(Boolean).join('/')
  const ready = mode === 'folder' ? source !== '.' : files.length > 0 && files.length <= 500
  const canCopy = ready && sourceListing.isSuccess && destinationListing.isSuccess
    && !current.isPending && !copy.isPending && job?.state !== 'running'

  function remember(update: Partial<Navigation>) {
    const next = { ...navigation, ...update }
    setNavigation(next)
    try {
      localStorage.setItem(navigationKey, JSON.stringify(next))
    } catch {
      // Navigation still works when storage is unavailable.
    }
  }

  function submit(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!canCopy) return
    copy.mutate({
      data: { mode, source, destination, ...(mode === 'files' ? { files, newFolder } : {}) },
    })
  }

  return (
    <>
      <div className="workspace">
        <fieldset className="mode">
          <legend>Modo de cópia</legend>
          <label>
            <input type="radio" name="mode" checked={mode === 'folder'} onChange={() => remember({ mode: 'folder' })} />
            Pasta inteira
          </label>
          <label>
            <input type="radio" name="mode" checked={mode === 'files'} onChange={() => remember({ mode: 'files' })} />
            Arquivos selecionados
          </label>
          <p>
            {mode === 'folder'
              ? 'A pasta aberta na origem é a pasta que será copiada.'
              : 'Abra uma pasta na origem e marque os arquivos que quer copiar.'}
          </p>
        </fieldset>
        <div className="pickers">
          <FolderPicker
            key={`source:${source}`}
            side="source"
            path={source}
            listing={sourceListing}
            onNavigate={(next) => {
              if (next !== source) {
                remember({ source: next })
                setFiles([])
              }
            }}
            selection={mode === 'files' ? {
              files,
              toggle: (name) => setFiles((selected) => selected.includes(name)
                ? selected.filter((file) => file !== name)
                : [...selected, name]),
            } : undefined}
            footer={mode === 'folder'
              ? sourceFolder ? <><strong>Pasta selecionada:</strong> {sourceFolder}</> : 'Abra uma pasta para selecioná-la.'
              : <><strong>{files.length} {files.length === 1 ? 'arquivo marcado' : 'arquivos marcados'}</strong> · até 500 por cópia</>}
          />
          <FolderPicker
            key={`destination:${destination}`}
            side="destination"
            path={destination}
            listing={destinationListing}
            onNavigate={(next) => remember({ destination: next })}
            footer={mode === 'files' ? (
              <label className="new-folder">
                Criar subpasta ao copiar
                <input type="text" value={newFolder} placeholder="Nome da subpasta (opcional)" onChange={(event) => setNewFolder(event.target.value)} />
              </label>
            ) : 'A pasta copiada mantém o nome original.'}
          />
        </div>
      </div>
      <footer className="copy-footer">
        <form className="copy-action" onSubmit={submit}>
          <div className="copy-summary">
            <strong>Resumo da cópia</strong>
            <p>
              {ready
                ? <>Copiar {mode === 'folder' ? 'a pasta' : files.length === 1 ? '1 arquivo' : `${files.length} arquivos`} para <code>{target}/</code></>
                : 'Selecione o que copiar para ver o destino final.'}
            </p>
          </div>
          <button className="primary" type="submit" disabled={!canCopy}>
            {copy.isPending ? 'Iniciando…' : 'Copiar'}
          </button>
        </form>
        {copy.error && <p role="alert">{errorMessage(copy.error)}</p>}
        <section className="copy-status" aria-label="Estado da cópia">
          {current.error && <p role="alert">Não foi possível consultar o status: {errorMessage(current.error)}</p>}
          {current.isPending && <p role="status">Consultando…</p>}
          {job ? (
            <>
              <p role="status">
                <strong>{job.state === 'running' ? 'Copiando' : job.state === 'succeeded' ? 'Cópia concluída' : 'Cópia falhou'}</strong>
                {' — '}<code>Mídia/{job.destination === '.' ? '' : `${job.destination}/`}</code>
              </p>
              <div className="progress">
                <progress aria-label="Progresso da cópia" max={100} value={job.progress} />
                <span>{job.progress}%</span>
              </div>
              {job.error && (
                <p role="alert">
                  {job.error} A origem foi mantida; arquivos concluídos podem ter ficado no destino.
                </p>
              )}
            </>
          ) : !current.isPending && !current.error && <p>Pronto. Nenhuma cópia nesta sessão.</p>}
        </section>
      </footer>
    </>
  )
}
