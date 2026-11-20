import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { TransferPage } from './app/transfers/TransferPage'
import './style.css'

const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
const root = document.getElementById('root')
if (!root) throw new Error('Elemento raiz ausente')

createRoot(root).render(
  <QueryClientProvider client={queryClient}>
    <TransferPage />
  </QueryClientProvider>,
)
