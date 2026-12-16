import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import type { SubmitEvent } from 'react'
import { getActiveJobsQueryKey, useActiveJobs, useBrowse, useStartCopy } from '../../generated/api'
import type { Request } from '../../generated/api'
import { FolderPicker } from './FolderPicker'
import { TransferList } from './TransferList'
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
  const active = useActiveJobs({
    query: { refetchInterval: (query) => query.state.data?.jobs.length ? 1000 : 5000 },
  })
  const copy = useStartCopy({
    mutation: {
      onSuccess: async () => {
        await queryClient.invalidateQueries({ queryKey: getActiveJobsQueryKey() })
      },
    },
  })
  const selected = selection[mode]
  const isFolderMode = mode === 'folders'
  const itemLabel = isFolderMode
    ? (selected.length === 1 ? '1 pasta marcada' : `${selected.length} pastas marcadas`)
    : (selected.length === 1 ? '1 arquivo marcado' : `${selected.length} arquivos marcados`)
  const subfolder = isFolderMode ? '' : newFolder
  const target = ['Mídia', destination === '.' ? '' : destination, subfolder].filter(Boolean).join('/')
  const ready = selected.length > 0 && selected.length <= 500
  const canCopy = ready && sourceListing.isSuccess && destinationListing.isSuccess
    && !copy.isPending && !active.data?.queueFull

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
            footer={selected.length > 500 ? <p role="alert">Selecione até 500 itens.</p> : <strong>{itemLabel}</strong>}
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
            ) : undefined}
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
        {active.data?.queueFull && <p className="queue-full" role="status">Fila cheia. Aguarde uma vaga para enviar outra cópia.</p>}
        {copy.error && <p role="alert">{errorMessage(copy.error)}</p>}
        <TransferList active={active} />
      </footer>
    </>
  )
}
