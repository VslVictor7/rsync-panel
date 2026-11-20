export function errorMessage(error: unknown) {
  if (typeof error === 'object' && error !== null && 'info' in error) {
    const data = error.info
    if (typeof data === 'object' && data !== null && 'detail' in data && typeof data.detail === 'string') {
      return data.detail
    }
    if ('status' in error && typeof error.status === 'number') return `O servidor respondeu com HTTP ${error.status}.`
  }
  return error instanceof Error ? error.message : 'Não foi possível concluir a solicitação.'
}
