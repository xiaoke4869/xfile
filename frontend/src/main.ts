import { createApp } from 'vue'
import { System } from '@wailsio/runtime'
import App from './App.vue'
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
const app=createApp(App)
installSystemLogging(app)
app.mount('#app')
