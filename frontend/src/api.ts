export type FileItem={name:string;path:string;directory:boolean;size:number;modified:number;link:boolean};
export type FolderView={label:string;path:string;entries:FileItem[]};
export type ArchiveResult={path:string;cancelled:boolean};
export const demoMode=new URLSearchParams(location.search).get('demo')==='1';
const demoRoot:FolderView={label:'Sample folder',path:'',entries:[
    {name:'notes',path:'notes',directory:true,size:0,modified:1797897600000,link:false},
    {name:'readme.md',path:'readme.md',directory:false,size:126,modified:1797897600000,link:false},
    {name:'preferences.json',path:'preferences.json',directory:false,size:84,modified:1797897600000,link:false},
]};
const notes:FolderView={label:'Sample folder',path:'notes',entries:[{name:'ideas.txt',path:'notes/ideas.txt',directory:false,size:58,modified:1797897600000,link:false}]};
let demoSelected=false,archives=0;
const bridge=()=>import('../bindings/xcsavepublic/core');
const normalizeFolder=(view:{label:string;path:string;entries:FileItem[]|null}):FolderView=>({...view,entries:view.entries??[]});
export const api={
    async openWebsite(url:string){if(demoMode){window.open(url,'_blank','noopener,noreferrer');return;}const {Browser}=await import('@wailsio/runtime');await Browser.OpenURL(url);},
    async selectFolder():Promise<FolderView>{if(!demoMode)return normalizeFolder(await (await bridge()).SelectFolder());demoSelected=true;return structuredClone(demoRoot);},
    async browse(path:string):Promise<FolderView>{if(!demoMode)return normalizeFolder(await (await bridge()).Browse(path));if(!demoSelected)return {label:'',path:'',entries:[]};return structuredClone(path==='notes'?notes:demoRoot);},
    async readText(path:string):Promise<string>{if(!demoMode)return (await bridge()).ReadText(path);return path.endsWith('.json')?'{"appearance":"system","localOnly":true}':'# xcsave Public Core\n\nThis is a local preview using sample data.\nNo original file is modified.';},
    async openFolder(path:string):Promise<void>{if(!demoMode)await (await bridge()).OpenFolder(path);},
    async backup(path:string):Promise<ArchiveResult>{if(!demoMode)return (await bridge()).BackupFolder(path);return {path:'Demo backups/folder-a/snapshot-'+(++archives)+'.zip',cancelled:false};},
    async export(path:string):Promise<ArchiveResult>{if(!demoMode)return (await bridge()).ExportFolder(path);return {path:'Demo exports/folder.zip',cancelled:false};},
    async exportTheme(text:string):Promise<ArchiveResult>{
        if(!demoMode)return (await bridge()).ExportTheme(text);
        const url=URL.createObjectURL(new Blob([text],{type:'application/json'})),anchor=document.createElement('a');anchor.href=url;anchor.download='theme.public-core.json';anchor.click();setTimeout(()=>URL.revokeObjectURL(url),1000);return {path:anchor.download,cancelled:false};
    },
    async copy(text:string){if(demoMode){await navigator.clipboard.writeText(text);return;}const {Clipboard}=await import('@wailsio/runtime');await Clipboard.SetText(text);},
};
