import { mount } from 'svelte'
import './app.css'
import App from './App.svelte'
import { warmUp } from './lib/highlight'
import { settings } from './lib/settings.svelte'

// Settings first, so the app never appears in the wrong colours.
void settings.load().then(() => mount(App, { target: document.getElementById('app')! }))
setTimeout(warmUp, 400)
