import { useQueryClient } from '@tanstack/react-query'
import type { UseQueryResult } from '@tanstack/react-query'
import { useState } from 'react'
import type { ReactNode, SubmitEvent } from 'react'
import { getBrowseQueryKey, getSearchQueryKey, useCreateFolder, useDeleteEntry, useRenameEntry, useSearch } from '../../generated/api'
import type { BrowseParams, Entry, ErrorModel, FoldersOutputBody } from '../../generated/api'
import { errorMessage } from './errorMessage'

interface Props {
  side: BrowseParams['side']
  path: string
  listing: Pick<UseQueryResult<FoldersOutputBody, ErrorModel>, 'data' | 'error' | 'isPending' | 'isFetching' | 'refetch'>
  onNavigate: (path: string) => void
  selection?: { kind: Entry['kind']; names: string[]; toggle: (name: string) => void }
  footer?: ReactNode
}

export function FolderPicker({ side, path, listing, onNavigate, selection, footer }: Props) {
  const { data, error, isPending, isFetching, refetch } = listing
  const [filter, setFilter] = useState('')
  const [submitted, setSubmitted] = useState<string | null>(null)
  const [creatingFolder, setCreatingFolder] = useState(false)
  const [selectedName, setSelectedName] = useState('')
  const [action, setAction] = useState<{ kind: 'rename' | 'delete'; entry: Entry }>()
  const queryClient = useQueryClient()
  const refresh = () => queryClient.invalidateQueries({ queryKey: getBrowseQueryKey({ side, path }), exact: true })
  const clearSearchCache = () => queryClient.invalidateQueries({ queryKey: getSearchQueryKey(), refetchType: 'none' })
  const createFolder = useCreateFolder({
    mutation: {
      onSuccess: async () => {
        clearSearch()
        setCreatingFolder(false)
        await clearSearchCache()
      },
      onSettled: refresh,
    },
  })
  async function doneOrganizing() {
    setAction(undefined)
    setSelectedName('')
    await clearSearchCache()
  }
  const renameEntry = useRenameEntry({ mutation: { onSuccess: doneOrganizing, onSettled: refresh } })
  const deleteEntry = useDeleteEntry({ mutation: { onSuccess: doneOrganizing, onSettled: refresh } })
  const mutating = renameEntry.isPending || deleteEntry.isPending
  const actionError = action?.kind === 'rename' ? renameEntry.error : deleteEntry.error
  const term = filter.trim()
  const foldedTerm = term.toLowerCase()
  const search = useSearch({ side, path, q: submitted ?? '' }, {
    query: {
      enabled: submitted !== null,
      retry: false,
      retryOnMount: false,
      refetchOnMount: false,
      refetchOnWindowFocus: false,
      refetchOnReconnect: false,
    },
  })
  const canSearch = [...term].length >= 3 && !search.isFetching
  const entries = data?.entries
    .filter((entry) => entry.name.toLowerCase().includes(foldedTerm))
    .sort((a, b) => Number(b.kind === 'folder') - Number(a.kind === 'folder'))
  const isSource = side === 'source'
  const selectedEntry = submitted === null ? entries?.find((entry) => entry.name === selectedName) : undefined
  const title = isSource ? 'Origem' : 'Destino'
  const root = isSource ? 'Downloads' : 'Mídia'
  const parts = path === '.' ? [] : path.split('/')
  const crumbs = [root, ...parts]

  function submitSearch(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!canSearch) return
    if (term === submitted) {
      void search.refetch()
    } else {
      setSubmitted(term)
    }
  }

  function clearSearch() {
    setFilter('')
    setSubmitted(null)
  }

  function submitFolder(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault()
    const name = String(new FormData(event.currentTarget).get('name') ?? '').trim()
    if (!name || createFolder.isPending || !data?.canCreateFolder) return
    createFolder.mutate({ data: { side, path, name } })
  }

  function submitAction(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!action || mutating || isSource) return
    const target = { path, name: action.entry.name, kind: action.entry.kind }
    if (action.kind === 'delete') {
      deleteEntry.mutate({ params: target })
    } else {
      const newName = String(new FormData(event.currentTarget).get('name') ?? '').trim()
      if (newName) renameEntry.mutate({ data: { ...target, newName } })
    }
  }

  function beginAction(kind: 'rename' | 'delete') {
    if (!selectedEntry) return
    renameEntry.reset()
    deleteEntry.reset()
    setAction({ kind, entry: selectedEntry })
  }

  return (
    <section className="folder-picker" aria-labelledby={`${side}-title`}>
      <header className="pane-heading">
        <h2 id={`${side}-title`}>{title}</h2>
        {isSource && data?.canCreateFolder === false && <span>Somente leitura</span>}
      </header>
      <div className="pane-toolbar">
        <button type="button" disabled={path === '.'} onClick={() => onNavigate(parts.slice(0, -1).join('/') || '.')}>
          <span aria-hidden="true">↑ </span>Subir um nível
        </button>
        <button type="button" disabled={isFetching} onClick={() => void refetch()}>
          <span aria-hidden="true">↻ </span>Atualizar
        </button>
        {data?.canCreateFolder && (
          <button type="button" aria-expanded={creatingFolder} disabled={creatingFolder || createFolder.isPending || !!action} onClick={() => {
            createFolder.reset()
            setCreatingFolder(true)
          }}>
            Nova pasta
          </button>
        )}
        {!isSource && (
          <>
            <button type="button" disabled={!selectedEntry || !!action || creatingFolder || isFetching} onClick={() => beginAction('rename')}>Renomear</button>
            <button type="button" disabled={!selectedEntry || !!action || creatingFolder || isFetching} onClick={() => beginAction('delete')}>Excluir</button>
          </>
        )}
      </div>
      <nav className="breadcrumb" aria-label={`Caminho: ${title}`}>
        {crumbs.map((part, i) => (
          <span key={i}>
            {i > 0 && <span className="crumb-divider" aria-hidden="true">›</span>}
            {i === crumbs.length - 1
              ? <span aria-current="location">{part}</span>
              : <button type="button" onClick={() => onNavigate(parts.slice(0, i).join('/') || '.')}>{part}</button>}
          </span>
        ))}
      </nav>
      {creatingFolder && (
        <form className="pane-search" aria-label={`Nova pasta: ${title}`} onSubmit={submitFolder}>
          <input autoFocus required name="name" aria-label="Nome da pasta" placeholder="Nome da pasta" maxLength={255} disabled={createFolder.isPending} />
          <button type="submit" disabled={createFolder.isPending}>Criar</button>
          <button type="button" disabled={createFolder.isPending} onClick={() => setCreatingFolder(false)}>Cancelar</button>
          {createFolder.error && <p role="alert">{errorMessage(createFolder.error)}</p>}
        </form>
      )}
      {action && (
        <form className="pane-search entry-action" aria-label={action.kind === 'delete' ? 'Confirmar exclusão' : 'Renomear item'} onSubmit={submitAction}>
          {action.kind === 'delete' ? (
            <p>
              Excluir permanentemente <code>{root}/{path === '.' ? '' : `${path}/`}{action.entry.name}</code>?
              {action.entry.kind === 'folder' && ' Só pastas vazias podem ser excluídas.'}
            </p>
          ) : (
            <input autoFocus required name="name" aria-label="Novo nome" defaultValue={action.entry.name} maxLength={255} disabled={mutating} />
          )}
          <button type="submit" disabled={mutating}>{action.kind === 'delete' ? 'Confirmar exclusão' : 'Salvar nome'}</button>
          <button type="button" disabled={mutating} onClick={() => setAction(undefined)}>Cancelar</button>
          {actionError && <p role="alert">{errorMessage(actionError)}</p>}
        </form>
      )}
      <form className="pane-search" aria-label={`Pesquisar: ${title}`} onSubmit={submitSearch}>
        <input
          type="search"
          aria-label={`Pesquisar nesta pasta: ${title}`}
          placeholder="Pesquisar nesta pasta"
          maxLength={120}
          value={filter}
          onChange={(event) => {
            setFilter(event.target.value)
            setSubmitted(null)
          }}
        />
        <button type="submit" disabled={!canSearch} title="Digite pelo menos 3 caracteres">
          Buscar em subpastas
        </button>
        {submitted !== null && <button type="button" onClick={clearSearch}>Voltar à lista</button>}
      </form>
      <div className="list-heading">{submitted === null ? 'Nome' : `Resultados para “${submitted}”`}</div>
      <div className="list-body">
        {submitted !== null ? (
          <>
            {search.isFetching && <p role="status">Buscando na pasta e nas subpastas…</p>}
            {search.error && <p role="alert">{errorMessage(search.error)}</p>}
            {search.data?.truncated && (
              <p role="status">Busca parcial. Abra uma pasta mais específica ou refine o termo.</p>
            )}
            {search.data?.entries.length === 0 && <p>Nenhum resultado encontrado.</p>}
            {!!search.data?.entries.length && (
              <ul className="entries" aria-label={`Resultados: ${title}`}>
                {search.data.entries.map((entry) => (
                  <li key={entry.path}>
                    <button
                      className="entry"
                      type="button"
                      title={entry.kind === 'file' ? 'Abrir a pasta do arquivo' : 'Abrir a pasta'}
                      onClick={() => {
                        const parent = entry.path.slice(0, Math.max(0, entry.path.lastIndexOf('/'))) || '.'
                        clearSearch()
                        onNavigate(entry.kind === 'folder' ? entry.path : parent)
                      }}
                    >
                      <span className={`item-icon ${entry.kind === 'folder' ? 'folder-icon' : 'file-icon'}`} aria-hidden="true" />
                      <span>
                        {entry.name}
                        <small className="result-path">{entry.path}</small>
                      </span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </>
        ) : (
          <>
            {isPending && <p role="status">Carregando pasta…</p>}
            {error && (
              <div className="listing-error">
                <p role="alert">{errorMessage(error)}</p>
                {path !== '.' && <button type="button" onClick={() => onNavigate('.')}>Voltar à raiz</button>}
              </div>
            )}
            {entries?.length === 0 && <p>{term ? 'Nenhum item corresponde à pesquisa nesta pasta.' : 'Esta pasta está vazia.'}</p>}
            {!!entries?.length && (
              <ul className="entries" aria-label={`Conteúdo: ${title}`}>
                {entries.map(({ name, kind }) => (
                  <li key={name} className={isSource ? undefined : 'destination-row'} data-selected={!isSource && selectedName === name}>
                    {!isSource && (
                      <input type="radio" name="destination-entry" aria-label={`Selecionar ${name}`} checked={selectedName === name}
                        disabled={!!action} onChange={() => setSelectedName(name)} />
                    )}
                    {kind === 'folder' ? (
                      <div className="folder-row" data-selected={selection?.kind === 'folder' && selection.names.includes(name)}>
                        {selection?.kind === 'folder' && (
                          <input
                            type="checkbox"
                            aria-label={`Marcar pasta ${name}`}
                            checked={selection.names.includes(name)}
                            onChange={() => selection.toggle(name)}
                          />
                        )}
                        <button className="entry" type="button" onClick={() => onNavigate(path === '.' ? name : `${path}/${name}`)}>
                          <span className="item-icon folder-icon" aria-hidden="true" />
                          {name}
                        </button>
                      </div>
                    ) : selection?.kind === 'file' ? (
                      <label className="entry" data-selected={selection.names.includes(name)}>
                        <input
                          type="checkbox"
                          checked={selection.names.includes(name)}
                          onChange={() => selection.toggle(name)}
                        />
                        <span className="item-icon file-icon" aria-hidden="true" />
                        {name}
                      </label>
                    ) : (
                      <span className="entry">
                        <span className="item-icon file-icon" aria-hidden="true" />
                        {name}
                      </span>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </>
        )}
      </div>
      {footer && <div className="pane-footer">{footer}</div>}
    </section>
  )
}
