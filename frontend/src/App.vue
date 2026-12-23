<script setup lang="ts">
import {computed,onMounted,onUnmounted,ref,watch} from 'vue';
import {FolderOpen,Folder,FileText,Search,Archive,Download,Palette,Settings,Files,ArrowLeft,RefreshCw,ChevronRight,Globe,ImagePlus,Upload,X,MoreHorizontal,Check,Copy} from 'lucide-vue-next';
import {api,demoMode,type FileItem,type FolderView} from './api';
import {defaultTheme,parseTheme,readTheme,resolveTheme,type Theme,type Mode} from './theme';
import {publicEndpoints,sourceSnapshot} from './public-config';
type Page='files'|'themes'|'settings';
const locale=ref<'system'|'zh-CN'|'en'>('system'),page=ref<Page>('files');
const english=computed(()=>locale.value==='en'||locale.value==='system'&&!/^zh/i.test(navigator.language));
const words:Record<string,[string,string]>={
 files:['本地文件','Local files'],themes:['主题与背景','Themes & backgrounds'],settings:['设置','Settings'],tagline:['整理、预览和备份本地文件。','Browse, preview and back up your local files.'],
 choose:['选择文件夹','Choose folder'],back:['上一级','Up one level'],refresh:['刷新','Refresh'],backup:['备份当前文件夹','Back up this folder'],export:['导出文件夹 ZIP','Export folder ZIP'],
 name:['名称','Name'],size:['大小','Size'],modified:['修改时间','Modified'],actions:['操作','Actions'],search:['搜索文件','Search files'],
 empty:['选择一个本地文件夹开始','Choose a local folder to begin'],emptyHint:['只有你主动选择的目录会被读取。','Only folders you explicitly choose can be read.'],
 noMatch:['没有符合条件的文件','No matching files'],noMatchHint:['试试其他名称，或清空关键词。','Try another name or clear the search.'],
 folder:['文件夹','Folder'],link:['链接（只显示）','Link (listed only)'],preview:['文本预览','Text preview'],open:['打开','Open'],showFolder:['在文件管理器中显示','Show in file manager'],
 previewHint:['只读预览，支持不超过 512 KiB 的 UTF-8 文本。','Read-only preview for UTF-8 text up to 512 KiB.'],
 close:['关闭','Close'],copyName:['复制名称','Copy name'],copyPath:['复制相对路径','Copy relative path'],copied:['已复制','Copied'],
 opened:['已打开文件夹','Folder opened'],backupDone:['备份已保存：','Backup saved: '],exportDone:['已导出：','Exported: '],cancelled:['已取消','Cancelled'],loading:['正在处理…','Working…'],items:['个条目','entries'],
 native:['本地桌面模式','Native desktop mode'],demo:['预览模式 · 文件操作使用虚构数据','Preview mode · File actions use sample data'],
 themeTitle:['让工作区成为你的样子','Make the workspace your own'],themeHint:['自定义颜色、导航文字和本地背景图，也可以导入或导出主题 JSON。','Customize colors, navigation labels and a local background image. Import or export a theme JSON file.'],
 mode:['外观','Appearance'],system:['跟随系统','Follow system'],light:['浅色','Light'],dark:['深色','Dark'],accent:['强调色','Accent color'],
 importTheme:['导入主题 JSON','Import theme JSON'],exportTheme:['导出当前主题','Export current theme'],reset:['恢复默认主题','Reset theme'],
 background:['本地背景图','Local background'],backgroundHint:['选择 PNG、JPEG 或 WebP，最大 8 MiB。图片只保存在本机主题中。','Choose PNG, JPEG or WebP, up to 8 MiB. Images stay in your local theme.'],
 addImage:['选择背景图','Choose background'],removeImage:['移除背景','Remove background'],labels:['自定义文字','Custom labels'],themeName:['主题名称','Theme name'],
 language:['语言 / Language','Language'],source:['公开源码 · 通用核心','Open source · Public core'],scope:['通用界面、主题和普通文件管理。','General UI, themes and ordinary file management.'],
 localOnly:['文件与主题保存在本地，程序不自动连接云端服务。','Files and themes stay local. The app does not automatically connect to cloud services.'],
 endpoints:['公开服务地址','Public service URLs'],endpointsHint:['这些地址属于公开客户端配置，不包含服务器登录或部署信息。','These are public client settings, without server login or deployment details.'],
 website:['官网','Website'],api:['公开 API','Public API'],updates:['更新接口','Update endpoint'],supported:['当前版本提供','Included here'],
 project:['项目源码','Project source'],developers:['开发者文档','Developer documentation'],downloads:['客户端下载','Client downloads'],snapshot:['对应客户端版本','Client reference version'],resources:['项目与开发','Project & development'],
 features:['目录浏览、只读文本预览、分目录 ZIP 备份、ZIP 导出、主题导入导出和中英文界面。','Folder browsing, read-only text preview, ZIP backups by folder, ZIP export, theme import/export and Chinese/English UI.'],
 limit:['每个文件夹最多显示 10,000 个条目。归档不覆盖文件，也不跟随目录内的符号链接。','Folders are limited to 10,000 entries. Archives never overwrite existing files or follow internal symlinks.'],
 themeImported:['主题已导入','Theme imported'],imageLarge:['背景图必须小于 8 MiB','Background image must be smaller than 8 MiB'],themeLarge:['主题文件必须小于 12 MiB','Theme file must be smaller than 12 MiB'],
 storageFull:['主题已应用，本地存储空间不足，可能无法在重启后保留。','Theme applied. Local storage is full, so it may not persist after reopening.'],
};
const t=(key:string)=>words[key]?.[english.value?1:0]||key;
const theme=ref<Theme>({...defaultTheme,colors:{},texts:{}});
const nav=(key:'files'|'themes'|'settings'|'tagline')=>theme.value.texts[key]||t(key);
const media=window.matchMedia('(prefers-color-scheme: dark)'),systemDark=ref(media.matches);
const mediaChanged=(event:MediaQueryListEvent)=>{systemDark.value=event.matches;};
const colors=computed(()=>resolveTheme(theme.value,systemDark.value));
const folder=ref<FolderView>({label:'',path:'',entries:[]}),query=ref(''),busy=ref(false),notice=ref(''),error=ref('');
const preview=ref<{name:string;text:string}|null>(null),themeInput=ref<HTMLInputElement>(),imageInput=ref<HTMLInputElement>();
const menu=ref<{file:FileItem;x:number;y:number}|null>(null),menuAnchor=ref<HTMLElement|null>(null);
const entries=computed(()=>folder.value.entries.filter(item=>query.value.trim().toLowerCase().split(/\s+/).filter(Boolean).every(part=>item.name.toLowerCase().includes(part))));
const parent=computed(()=>folder.value.path.split('/').slice(0,-1).join('/'));
const trail=computed(()=>folder.value.path.split('/').filter(Boolean));
const shortSize=(size:number)=>size>=1024*1024?(size/1024/1024).toFixed(1)+' MiB':size>=1024?(size/1024).toFixed(1)+' KiB':size+' B';
const date=(time:number)=>new Intl.DateTimeFormat(english.value?'en':'zh-CN',{dateStyle:'medium',timeStyle:'short'}).format(new Date(time));
async function run(action:()=>Promise<void>){
 if(busy.value)return;busy.value=true;notice.value='';error.value='';menu.value=null;
 try{await action();}catch(cause){error.value=cause instanceof Error?cause.message:String(cause);}finally{busy.value=false;}
}
async function choose(){await run(async()=>{folder.value=await api.selectFolder();query.value='';});}
async function browse(path:string){await run(async()=>{folder.value=await api.browse(path);query.value='';});}
async function open(item:FileItem){if(item.link)return;if(item.directory){await browse(item.path);return;}await run(async()=>{preview.value={name:item.name,text:await api.readText(item.path)};});}
async function openInManager(item:FileItem){await run(async()=>{await api.openFolder(item.path);notice.value=t('opened');});}
async function archive(kind:'backup'|'export'){await run(async()=>{const result=await (kind==='backup'?api.backup(folder.value.path):api.export(folder.value.path));notice.value=result.cancelled?t('cancelled'):t(kind==='backup'?'backupDone':'exportDone')+result.path;});}
async function copy(value:string){await run(async()=>{await api.copy(value);notice.value=t('copied');});}
function showMenu(event:MouseEvent,item:FileItem){event.preventDefault();event.stopPropagation();menuAnchor.value=event.currentTarget as HTMLElement;menu.value={file:item,x:Math.max(8,Math.min(event.clientX,innerWidth-236)),y:Math.max(8,Math.min(event.clientY,innerHeight-205))};}
function keyboardMenu(event:KeyboardEvent,item:FileItem){if(event.key==='ContextMenu'||event.key==='F10'&&event.shiftKey){event.preventDefault();const rect=(event.currentTarget as HTMLElement).getBoundingClientRect();showMenu({preventDefault(){},stopPropagation(){},currentTarget:event.currentTarget,clientX:rect.left,clientY:rect.bottom} as MouseEvent,item);}}
function dismissMenu(){menu.value=null;menuAnchor.value?.focus({preventScroll:true});}
function menuKeys(event:KeyboardEvent){
 if(event.key==='Escape'){event.preventDefault();dismissMenu();return;}
 if(!['ArrowDown','ArrowUp','Home','End'].includes(event.key))return;
 event.preventDefault();const list=Array.from(document.querySelectorAll<HTMLButtonElement>('.context-menu button:not(:disabled)'));if(!list.length)return;
 const current=list.indexOf(document.activeElement as HTMLButtonElement),index=event.key==='Home'?0:event.key==='End'?list.length-1:(current+(event.key==='ArrowDown'?1:-1)+list.length)%list.length;list[index].focus();
}
async function importTheme(event:Event){
 const file=(event.target as HTMLInputElement).files?.[0];if(!file)return;
 await run(async()=>{if(file.size>12*1024*1024)throw Error(t('themeLarge'));theme.value=parseTheme(JSON.parse(await file.text()));notice.value=t('themeImported');});
 (event.target as HTMLInputElement).value='';
}
async function setImage(event:Event){
 const file=(event.target as HTMLInputElement).files?.[0];if(!file)return;
 await run(async()=>{
  if(file.size>8*1024*1024)throw Error(t('imageLarge'));
  const backgroundImage=await new Promise<string>((resolve,reject)=>{const reader=new FileReader();reader.onload=()=>resolve(String(reader.result));reader.onerror=reject;reader.readAsDataURL(file);});
  theme.value=parseTheme({...theme.value,backgroundImage});
 });(event.target as HTMLInputElement).value='';
}
async function exportTheme(){await run(async()=>{const result=await api.exportTheme(JSON.stringify(parseTheme(theme.value),null,2)+'\n');notice.value=result.cancelled?t('cancelled'):t('exportDone')+result.path;});}
function resetTheme(){theme.value={...defaultTheme,colors:{},texts:{}};}
function setMode(value:Mode){theme.value={...theme.value,mode:value};}
function setAccent(value:string){theme.value={...theme.value,colors:{...theme.value.colors,accent:value}};}
function setLabel(key:'files'|'themes'|'settings'|'tagline',value:string){theme.value={...theme.value,texts:{...theme.value.texts,[key]:value}};}
function outside(event:PointerEvent){if(!(event.target as HTMLElement).closest('.context-menu'))menu.value=null;}
function escape(event:KeyboardEvent){if(event.key==='Escape'){if(menu.value)dismissMenu();else preview.value=null;}}
watch([colors,()=>theme.value.backgroundImage],()=>{
 for(const [key,value]of Object.entries(colors.value))document.documentElement.style.setProperty('--'+key,value);
 document.documentElement.dataset.mode=theme.value.mode==='dark'||theme.value.mode==='system'&&systemDark.value?'dark':'light';
},{immediate:true});
watch(theme,()=>{try{localStorage.setItem('xcsave-public-core:theme',JSON.stringify(parseTheme(theme.value)));}catch{notice.value=t('storageFull');}},{deep:true});
watch(locale,()=>{try{localStorage.setItem('xcsave-public-core:language',locale.value);}catch{}document.documentElement.lang=english.value?'en':'zh-CN';});
watch(menu,async value=>{if(value){await new Promise<void>(resolve=>requestAnimationFrame(()=>resolve()));document.querySelector<HTMLButtonElement>('.context-menu button:not(:disabled)')?.focus({preventScroll:true});}});
onMounted(async()=>{
 try{theme.value=readTheme(localStorage);const value=localStorage.getItem('xcsave-public-core:language');if(value==='en'||value==='zh-CN')locale.value=value;}catch{}
 document.documentElement.lang=english.value?'en':'zh-CN';media.addEventListener('change',mediaChanged);window.addEventListener('pointerdown',outside);window.addEventListener('keydown',escape);
 if(!demoMode)await browse('');
});
onUnmounted(()=>{media.removeEventListener('change',mediaChanged);window.removeEventListener('pointerdown',outside);window.removeEventListener('keydown',escape);});
</script>
<template>
 <div class="app-shell" :style="theme.backgroundImage?{'--background-image':`url('${theme.backgroundImage}')`}:{}">
  <aside class="sidebar" aria-label="Navigation">
   <div class="brand"><span class="brand-icon">x</span><div><strong>xcsave</strong><small>PUBLIC CORE</small></div></div>
   <span class="nav-label">{{t('source')}}</span>
   <nav><button :aria-label="nav('files')" :class="{active:page==='files'}" @click="page='files'"><Files :size="20"/><span>{{nav('files')}}</span><ChevronRight :size="14"/></button><button :aria-label="nav('themes')" :class="{active:page==='themes'}" @click="page='themes'"><Palette :size="20"/><span>{{nav('themes')}}</span><ChevronRight :size="14"/></button><button :aria-label="nav('settings')" :class="{active:page==='settings'}" @click="page='settings'"><Settings :size="20"/><span>{{nav('settings')}}</span><ChevronRight :size="14"/></button></nav>
   <div class="sidebar-bottom"><span class="local-dot"/>{{t('scope')}}<small>{{sourceSnapshot}} source snapshot</small></div>
  </aside>
  <div class="main-shell">
   <header class="topbar"><span>{{nav(page)}}</span><div><span class="edition">{{t('source')}}</span><button class="icon-button" :aria-label="t('website')" @click="api.openWebsite(publicEndpoints.website)"><Globe :size="18"/></button></div></header>
   <main>
    <div class="mode-banner" :class="{demo:demoMode}"><span class="local-dot"/>{{t(demoMode?'demo':'native')}}</div>
    <div v-if="notice" class="notice" role="status"><Check :size="17"/><span>{{notice}}</span></div><div v-if="error" class="error" role="alert">{{error}}</div>
    <section v-if="page==='files'" class="files-page">
     <div class="page-heading"><div><p class="eyebrow">LOCAL WORKSPACE</p><h1>{{nav('files')}}</h1><p>{{nav('tagline')}}</p></div><button class="button primary" :disabled="busy" @click="choose"><FolderOpen :size="18"/>{{t('choose')}}</button></div>
     <div class="card file-card">
      <div class="file-toolbar"><div class="breadcrumbs"><button :disabled="!folder.path||busy" :aria-label="t('back')" @click="browse(parent)"><ArrowLeft :size="17"/></button><strong>{{folder.label||t('files')}}</strong><template v-for="(part,index) in trail" :key="index"><ChevronRight :size="13"/><button :disabled="busy" @click="browse(trail.slice(0,index+1).join('/'))">{{part}}</button></template></div><button class="icon-button" :disabled="!folder.label||busy" :aria-label="t('refresh')" @click="browse(folder.path)"><RefreshCw :size="17"/></button></div>
      <div class="file-tools"><label class="search"><Search :size="17"/><input v-model="query" :aria-label="t('search')" :placeholder="t('search')" maxlength="160"></label><button class="button" :disabled="!folder.label||busy" @click="archive('backup')"><Archive :size="16"/>{{t('backup')}}</button><button class="button" :disabled="!folder.label||busy" @click="archive('export')"><Download :size="16"/>{{t('export')}}</button></div>
      <div v-if="!folder.label" class="empty-state"><span><FolderOpen :size="32"/></span><h2>{{t('empty')}}</h2><p>{{t('emptyHint')}}</p><button class="button" :disabled="busy" @click="choose">{{t('choose')}}</button></div>
      <div v-else-if="!entries.length" class="empty-state"><Search :size="28"/><h2>{{t('noMatch')}}</h2><p>{{t('noMatchHint')}}</p></div>
      <div v-else class="file-list" role="list" :aria-label="t('files')">
       <div class="list-head"><span>{{t('name')}}</span><span>{{t('size')}}</span><span>{{t('modified')}}</span><span>{{t('actions')}}</span></div>
       <div v-for="item in entries" :key="item.path" class="file-row" role="listitem" @contextmenu="showMenu($event,item)">
        <button class="file-name" :disabled="busy||item.link" @click="open(item)" @keydown="keyboardMenu($event,item)"><span class="file-icon" :class="{folder:item.directory}"><Folder v-if="item.directory" :size="21"/><FileText v-else :size="21"/></span><span><strong>{{item.name}}</strong><small>{{item.link?t('link'):item.directory?t('folder'):item.path}}</small></span></button><span class="file-size">{{item.directory?'—':shortSize(item.size)}}</span><span class="file-date">{{date(item.modified)}}</span><button class="icon-button row-menu" :aria-label="t('actions')+': '+item.name" @click="showMenu($event,item)"><MoreHorizontal :size="19"/></button>
       </div>
      </div>
      <div class="file-footer"><span>{{busy?t('loading'):entries.length+' '+t('items')}}</span><span>{{t('limit')}}</span></div>
     </div>
    </section>
    <section v-else-if="page==='themes'" class="themes-page">
     <div class="page-heading"><div><p class="eyebrow">PERSONALIZE</p><h1>{{t('themeTitle')}}</h1><p>{{t('themeHint')}}</p></div></div>
     <div class="theme-layout"><div class="card theme-controls">
       <h2>{{t('mode')}}</h2><div class="mode-options"><button v-for="value in (['system','light','dark'] as const)" :key="value" :aria-pressed="theme.mode===value" @click="setMode(value)">{{t(value)}}</button></div>
       <div class="setting-row"><label for="accent">{{t('accent')}}</label><input id="accent" type="color" :value="colors.accent" @input="setAccent(($event.target as HTMLInputElement).value)"></div>
       <label class="field"><span>{{t('themeName')}}</span><input v-model="theme.name" maxlength="80"></label><h2>{{t('labels')}}</h2>
       <label v-for="key in (['files','themes','settings','tagline'] as const)" :key="key" class="field"><span>{{t(key)}}</span><input :value="theme.texts[key]||''" :placeholder="t(key)" maxlength="80" @input="setLabel(key,($event.target as HTMLInputElement).value)"></label>
      </div><div class="theme-side"><div class="card background-card"><span class="feature-icon"><ImagePlus :size="27"/></span><h2>{{t('background')}}</h2><p>{{t('backgroundHint')}}</p><div class="theme-preview" :style="theme.backgroundImage?{backgroundImage:`url('${theme.backgroundImage}')`}:{}"><span>x</span><strong>{{theme.name||'xcsave'}}</strong><small>{{t('scope')}}</small></div><div class="inline-actions"><button class="button" :disabled="busy" @click="imageInput?.click()"><ImagePlus :size="16"/>{{t('addImage')}}</button><button class="text-button" :disabled="!theme.backgroundImage" @click="theme.backgroundImage=''">{{t('removeImage')}}</button></div></div>
       <div class="card"><h2>{{t('themes')}}</h2><div class="stack-actions"><button class="button" :disabled="busy" @click="themeInput?.click()"><Upload :size="16"/>{{t('importTheme')}}</button><button class="button" :disabled="busy" @click="exportTheme"><Download :size="16"/>{{t('exportTheme')}}</button><button class="text-button" @click="resetTheme">{{t('reset')}}</button></div></div></div></div>
     <input ref="themeInput" type="file" accept=".json,application/json" hidden @change="importTheme"><input ref="imageInput" type="file" accept="image/png,image/jpeg,image/webp" hidden @change="setImage">
    </section>
    <section v-else class="settings-page">
     <div class="page-heading"><div><p class="eyebrow">PREFERENCES</p><h1>{{t('settings')}}</h1><p>{{t('localOnly')}}</p></div></div>
     <div class="card"><h2>{{t('language')}}</h2><div class="mode-options language-options"><button v-for="value in (['system','zh-CN','en'] as const)" :key="value" :aria-pressed="locale===value" @click="locale=value">{{value==='system'?t('system'):value==='zh-CN'?'简体中文':'English'}}</button></div></div>
     <div class="card"><h2>{{t('supported')}}</h2><p>{{t('features')}}</p><p>{{t('snapshot')}}: {{sourceSnapshot}}</p></div>
     <div class="card"><h2>{{t('resources')}}</h2><div class="stack-actions"><button v-for="key in (['project','developers','downloads'] as const)" :key="key" class="button" :disabled="busy" @click="run(()=>api.openWebsite(publicEndpoints[key]))"><Globe :size="16"/>{{t(key)}}</button></div></div>
     <div class="card endpoint-card"><h2>{{t('endpoints')}}</h2><p>{{t('endpointsHint')}}</p><dl><div v-for="(value,key) in publicEndpoints" :key="key"><dt>{{t(key)}}</dt><dd>{{value}}</dd></div></dl></div>
    </section>
   </main>
  </div>
  <div v-if="menu" class="context-menu" role="menu" :style="{left:menu.x+'px',top:menu.y+'px'}" @keydown="menuKeys">
   <button role="menuitem" :disabled="busy||menu.file.link" @click="open(menu!.file);menu=null"><FolderOpen :size="15"/>{{t(menu.file.directory?'open':'preview')}}</button><button role="menuitem" :disabled="busy" @click="copy(menu!.file.name)"><Copy :size="15"/>{{t('copyName')}}</button><button role="menuitem" :disabled="busy" @click="copy(menu!.file.path)"><Copy :size="15"/>{{t('copyPath')}}</button><button role="menuitem" :disabled="busy||menu.file.link" @click="openInManager(menu!.file)"><Folder :size="15"/>{{t('showFolder')}}</button>
  </div>
  <div v-if="preview" class="dialog-overlay" @click.self="preview=null"><section class="preview-dialog" role="dialog" aria-modal="true" aria-labelledby="preview-heading"><header><div><h2 id="preview-heading">{{preview.name}}</h2><p>{{t('previewHint')}}</p></div><button class="icon-button" :aria-label="t('close')" @click="preview=null"><X :size="20"/></button></header><pre>{{preview.text}}</pre></section></div>
 </div>
</template>
