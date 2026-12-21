import { createApp } from 'vue'
import OfflineEditor from './OfflineEditor.vue'
import ManagedEditor from './ManagedEditor.vue'
import '../theme.css'

const managed = new URLSearchParams(location.search).get('mode') === 'managed'
if (managed) document.title = 'Boxer 受管編輯器'
createApp(managed ? ManagedEditor : OfflineEditor).mount('#boxer')
