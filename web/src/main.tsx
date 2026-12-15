import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClientProvider } from '@tanstack/react-query'
import { createQueryClient } from '@/lib/query-client'
import { BrowserRouter } from 'react-router-dom'
import { AttentionProvider } from './hooks/useAttention'
import { AppThemeProvider } from './components/AppThemeProvider'
import './index.css'
import App from './App'
import { ThemeFavicon } from './components/ThemeFavicon'
import { Toaster } from '@/components/ui/sonner'
import { DataTooltipLayer } from '@/components/ui/data-tooltip-layer'
import { ActionTrailRecorder } from '@/components/issues/ActionTrailRecorder'
import { applyCachedPalette } from './lib/palettes'
import { initErrtrack } from './lib/errtrack'
import { toast } from 'sonner'
import { notifyDemoReadOnly } from './lib/demo'

// Error reporting → Honeybadger via the backend proxy. Fire-and-forget: the
// SDK turns on once /api/config confirms reporting is enabled; errors in the
// few ms before that are lost by design (fail-safe off, see lib/errtrack).
void initErrtrack()

// A Playground refusal nobody caught (a direct API call outside React Query)
// still gets the one warning, and the browser does not log it as an error.
window.addEventListener('unhandledrejection', event => {
  if (notifyDemoReadOnly(event.reason, m => toast.info(m, { id: 'demo-read-only' }))) event.preventDefault()
})

// Apply the last-known palette synchronously, before the tree renders, so a
// reload doesn't flash the default colors. PaletteProvider then
// reconciles with the server.
applyCachedPalette()

const queryClient = createQueryClient()

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <AppThemeProvider>
        <ThemeFavicon />
        <BrowserRouter>
          <AttentionProvider>
            <App />
          </AttentionProvider>
          <Toaster position="bottom-right" />
          <DataTooltipLayer />
          {/* The last clicks, pages and errors, for an issue report. */}
          <ActionTrailRecorder />
        </BrowserRouter>
      </AppThemeProvider>
    </QueryClientProvider>
  </StrictMode>,
)
