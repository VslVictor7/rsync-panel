import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import type { SubmitEvent } from 'react'
import { getCurrentJobQueryKey, useBrowse, useCurrentJob, useStartCopy } from '../../generated/api'
import type { Request } from '../../generated/api'
import { FolderPicker } from './FolderPicker'
import { errorMessage } from './errorMessage'

type CopyMode = Exclude<Request['mode'], 'folder'>
type Navigation = Pick<Request, 'source' | 'destination'> & { mode: CopyMode }
const noSelection: Record<CopyMode, string[]> = { folders: [], files: [] }
const navigationKey = 'rsync-panel.navigation'
const initialNavigation: Navigation = { mode: 'folders', source: '.', destination: '.' }

function restoreNavigation(): Navigation {
  try {
    const saved = localStorage.getItem(navigationKey)
    if (saved) {
      const data: Partial<Request> | null = JSON.parse(saved)
      if (data && (data.mode === 'folder' || data.mode === 'folders' || data.mode === 'files') &&
        typeof data.source === 'string' && data.source &&
        typeof data.destination === 'string' && data.destination) {
        return { mode: data.mode === 'folder' ? 'folders' : data.mode, source: data.source, destination: data.destination }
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
  const [selection, setSelection] = useState(noSelection)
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
  const jobFolders = job?.folders ?? []
  const completedFolders = job?.completedFolders ?? 0
  const activeFolder = jobFolders[completedFolders]
  const selected = selection[mode]
  const isFolderMode = mode === 'folders'
  const itemLabel = isFolderMode
    ? (selected.length === 1 ? '1 pasta marcada' : `${selected.length} pastas marcadas`)
    : (selected.length === 1 ? '1 arquivo marcado' : `${selected.length} arquivos marcados`)
  const subfolder = isFolderMode ? '' : newFolder
  const target = ['Mídia', destination === '.' ? '' : destination, subfolder].filter(Boolean).join('/')
  const ready = selected.length > 0 && selected.length <= 500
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

  function toggle(name: string) {
    setSelection((previous) => {
      const items = previous[mode]
      return {
        ...previous,
        [mode]: items.includes(name) ? items.filter((item) => item !== name) : [...items, name],
      }
    })
  }

  function submit(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!canCopy) return
    copy.mutate({
      data: { mode, source, destination, ...(isFolderMode ? { folders: selected } : { files: selected, newFolder }) },
    })
  }

  return (
    <>
      <div className="workspace">
        <fieldset className="mode">
          <legend>Modo de cópia</legend>
          <label>
            <input type="radio" name="mode" checked={isFolderMode} onChange={() => remember({ mode: 'folders' })} />
            Pastas selecionadas
          </label>
          <label>
            <input type="radio" name="mode" checked={mode === 'files'} onChange={() => remember({ mode: 'files' })} />
            Arquivos selecionados
          </label>
          <p>
            {isFolderMode
              ? 'Marque as pastas que quer copiar por inteiro. Clique no nome de uma pasta para abri-la.'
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
                setSelection(noSelection)
              }
            }}
            selection={{ kind: isFolderMode ? 'folder' : 'file', names: selected, toggle }}
            footer={<><strong>{itemLabel}</strong> · até 500 por cópia</>}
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
            ) : 'Cada pasta copiada mantém seu nome original.'}
          />
        </div>
      </div>
      <footer className="copy-footer">
        <form className="copy-action" onSubmit={submit}>
          <div className="copy-summary">
            <strong>Resumo da cópia</strong>
            <p>
              {ready
                ? <>Copiar {itemLabel} para <code>{target}/</code>.</>
                : 'Selecione o que copiar para ver o destino final.'}
            </p>
            {ready && isFolderMode && (
              <ul className="copy-paths" aria-label="Caminhos finais">
                {selected.map((name) => <li key={name}><code>{target}/{name}/</code></li>)}
              </ul>
            )}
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
              {jobFolders.length > 0 && (
                <p>
                  {completedFolders} de {jobFolders.length} {jobFolders.length === 1 ? 'pasta concluída' : 'pastas concluídas'}.
                  {activeFolder && (job.state === 'running'
                    ? <> Copiando pasta {completedFolders + 1} de {jobFolders.length}: <strong>{activeFolder}</strong>.</>
                    : <> Falhou em <strong>{activeFolder}</strong>.</>)}
                </p>
              )}
              <div className="progress">
                <progress aria-label={activeFolder ? 'Progresso da pasta atual' : 'Progresso da cópia'} max={100} value={job.progress} />
                <span>{job.progress}%</span>
              </div>
              {job.error && (
                <p role="alert">
                  {job.error} A origem foi mantida; arquivos concluídos podem ter ficado no destino.
                </p>
              )}
              {jobFolders.length > 0 && job.state !== 'succeeded' && (
                <details>
                  <summary>Estado de cada pasta</summary>
                  <ol className="copy-paths">
                    {jobFolders.map((name, index) => (
                      <li key={name}>
                        <strong>{name}</strong> — {
                          index < completedFolders ? 'Concluída'
                            : index > completedFolders ? 'Não iniciada'
                              : job.state === 'running' ? 'Copiando' : 'Falhou'
                        }
                      </li>
                    ))}
                  </ol>
                </details>
              )}
            </>
          ) : !current.isPending && !current.error && <p>Pronto. Nenhuma cópia nesta sessão.</p>}
        </section>
      </footer>
    </>
  )
}
