import { createApp } from 'vue'
import App from './App.vue'
import FeatureApp from './FeatureApp.vue'
import { System } from '@wailsio/runtime'
import { featureKind } from './feature-window'
import { native } from './api'
import { installSystemLogging } from './system-log'
import { initializeTheme } from './theme'
import './style.css'
const disposeTheme=initializeTheme()
if(import.meta.hot)import.meta.hot.dispose(disposeTheme)
// The runtime environment may arrive after the page starts in a native WebView.
if(native&&(System.IsMac()||/Mac/i.test(navigator.platform)))document.documentElement.classList.add('native-mac')
// Text inputs match :focus-visible even after a click; show rings only for keyboard navigation.
document.addEventListener('keydown',event=>{if(event.key==='Tab')document.documentElement.classList.add('keyboard-navigation')},true)
document.addEventListener('pointerdown',()=>document.documentElement.classList.remove('keyboard-navigation'),true)
// Both roots share the initial stylesheet; only the selected root is mounted.
const app=createApp(featureKind?FeatureApp:App)
installSystemLogging(app)
app.mount('#app')
export const ready=Promise.resolve()
