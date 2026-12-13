import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import App from './App.tsx'

const rootElement = document.getElementById('root')
if (!rootElement) {
  throw new Error('index.html has no element with id "root" to render the app into')
}

createRoot(rootElement).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
