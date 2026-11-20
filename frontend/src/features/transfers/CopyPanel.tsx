import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import type { SubmitEvent } from 'react'
import { getCurrentJobQueryKey, useCurrentJob, useStartCopy } from '../../generated/api'
import type { Request } from '../../generated/api'
import { FolderPicker } from './FolderPicker'
import { errorMessage } from './errorMessage'

export function CopyPanel() {
  const [mode, setMode] = useState<Request['mode']>('folder')
  const [source, setSource] = useState('.')
  const [files, setFiles] = useState<string[]>([])
  const [destination, setDestination] = useState('.')
  const [newFolder, setNewFolder] = useState('')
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
  const subfolder = mode === 'folder' ? (source === '.' ? '' : source.split('/').at(-1)) : newFolder
  const target = [destination === '.' ? '' : destination, subfolder].filter(Boolean).join('/')
  const ready = mode === 'folder' ? source !== '.' : files.length > 0 && files.length <= 500

  function submit(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!ready || copy.isPending || job?.state === 'running') return
    copy.mutate({
      data: { mode, source, destination, ...(mode === 'files' ? { files, newFolder } : {}) },
    })
  }

  return (
    <>
      <form onSubmit={submit}>
        <fieldset className="mode">
          <legend>O que copiar?</legend>
          <label>
            <input type="radio" name="mode" checked={mode === 'folder'} onChange={() => setMode('folder')} />
            Pasta inteira
          </label>
          <label>
            <input type="radio" name="mode" checked={mode === 'files'} onChange={() => setMode('files')} />
            Arquivos selecionados
          </label>
        </fieldset>
        <p>
          {mode === 'folder'
            ? 'Abra a pasta que quer copiar. A pasta aberta é a selecionada.'
            : 'Abra uma pasta e marque de 1 a 500 arquivos que quer copiar.'}
        </p>
        <div className="pickers">
          <FolderPicker
            side="source"
            path={source}
            onNavigate={(next) => { setSource(next); setFiles([]) }}
            selection={mode === 'files' ? {
              files,
              toggle: (name) => setFiles((selected) => selected.includes(name)
                ? selected.filter((file) => file !== name)
                : [...selected, name]),
            } : undefined}
          />
          <FolderPicker side="destination" path={destination} onNavigate={setDestination} />
        </div>
        {mode === 'files' && (
          <p>
            <label htmlFor="new-folder">Nova subpasta (opcional): </label>
            <input id="new-folder" type="text" value={newFolder} onChange={(event) => setNewFolder(event.target.value)} />
          </p>
        )}
        <p>
          <strong>Destino final: </strong>
          {ready ? <code>destino/{target ? `${target}/` : ''}</code> : '—'}
          {mode === 'files' && ` · ${files.length} selecionado(s)`}
        </p>
        <button type="submit" disabled={!ready || current.isPending || copy.isPending || job?.state === 'running'}>
          {copy.isPending ? 'Iniciando…' : 'Copiar'}
        </button>
        {copy.error && <p role="alert">{errorMessage(copy.error)}</p>}
      </form>
      <section aria-labelledby="status-heading">
        <h2 id="status-heading">Status</h2>
        {current.error && <p role="alert">Não foi possível consultar o status: {errorMessage(current.error)}</p>}
        {current.isPending && <p role="status">Consultando…</p>}
        {job ? (
          <>
            <p role="status">
              {job.state === 'running' ? 'Copiando' : job.state === 'succeeded' ? 'Cópia concluída' : 'Cópia falhou'}
              {' — '}<code>destino/{job.destination === '.' ? '' : `${job.destination}/`}</code>
            </p>
            <progress aria-label="Progresso da cópia" max={100} value={job.progress} />{' '}
            {job.progress}%
            {job.error && (
              <p role="alert">
                {job.error} A origem foi mantida; arquivos concluídos podem ter ficado no destino.
              </p>
            )}
          </>
        ) : !current.isPending && !current.error && <p>Nenhuma cópia nesta sessão do servidor.</p>}
      </section>
    </>
  )
}
