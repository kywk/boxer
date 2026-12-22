import { createApp } from 'vue'
import App from './App.vue'
import './theme.css'
import { bindDocument, t } from './i18n'

bindDocument(() => t('title.workbench'))

createApp(App).mount('#boxer')
