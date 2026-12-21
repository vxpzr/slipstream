import { mount } from 'svelte'
import './app.css'
import App from './App.svelte'
import { warmUp } from './lib/highlight'
import { settings } from './lib/settings.svelte'

const target = document.getElementById('app')!

if (location.search === '?setup') {
  void import('./setup/Setup.svelte').then(({ default: Setup }) => mount(Setup, { target }))
} else {
  // Settings first, so the app never appears in the wrong colours.
  void settings.load().then(() => mount(App, { target }))
  setTimeout(warmUp, 400)
}
