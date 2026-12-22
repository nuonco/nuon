import React from 'react'
import ReactDOM from 'react-dom/client'
import { App } from './App'
import { LiteApp } from './lite/LiteApp'
import { isLiteDashboard } from './lite/is-lite'

const container = document.getElementById('root')!

const root = (globalThis.__reactRoot ??= ReactDOM.createRoot(container))
// Lite has no join screen, and sign-in sends new users to /join under either dashboard.
const useLite = isLiteDashboard() && window.location.pathname !== '/join'
root.render(useLite ? <LiteApp /> : <App />)

if (import.meta.hot) {
  import.meta.hot.accept()
}
