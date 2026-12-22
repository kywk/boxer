import { createApp } from 'vue'
import OfflineEditor from './OfflineEditor.vue'
import ManagedEditor from './ManagedEditor.vue'
import '../theme.css'
import { bindDocument, t } from '../i18n'

const managed = new URLSearchParams(location.search).get('mode') === 'managed'
bindDocument(() => t(managed ? 'title.managed' : 'title.offline'))
createApp(managed ? ManagedEditor : OfflineEditor).mount('#boxer')
