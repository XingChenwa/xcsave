import type {PS5Backup, PS5Console} from '../../types';

export type BackupState = 'editable' | 'unprepared' | 'missing';
export type LibraryFilters = {
    query: string; host: string; owner: string; platform: string;
    legacyHost?: string;
    state: 'all' | BackupState; sort: 'newest' | 'oldest' | 'name' | 'largest';
};
export const DEFAULT_FILTERS: LibraryFilters = {query:'',host:'all',owner:'all',platform:'all',state:'all',sort:'newest'};
const filterKey = 'xcsave:save-library:v1';
const consoleKey = 'xcsave:preferred-ps5';
const ipv4 = /^(?:(?:25[0-5]|2[0-4]\d|1?\d?\d)\.){3}(?:25[0-5]|2[0-4]\d|1?\d?\d)$/;
type Store = Pick<Storage,'getItem'|'setItem'>;
const text = (value: unknown, limit: number) => typeof value === 'string' ? value.replace(/[\x00-\x1f]/g,'').slice(0,limit) : '';
const normal = (value: unknown) => String(value ?? '').normalize('NFKC').toLowerCase().trim();
function storage(): Store | undefined {try {return globalThis.localStorage;} catch {return undefined;}}

export function cleanFilters(value: unknown): LibraryFilters {
    const source = value && typeof value === 'object' && !Array.isArray(value) ? value as Partial<LibraryFilters> : {};
    return {
        query:text(source.query,320),host:text(source.host,128)||'all',owner:text(source.owner,128)||'all',
        ...(typeof source.host==='string' && /^[a-f0-9]{12}$/i.test(source.host) && typeof source.legacyHost==='string' && ipv4.test(source.legacyHost) ? {legacyHost:source.legacyHost} : {}),
        platform:typeof source.platform==='string' && /^[a-z0-9_-]{1,24}$/.test(source.platform) ? source.platform : 'all',
        state:['editable','unprepared','missing'].includes(source.state || '') ? source.state as LibraryFilters['state'] : 'all',
        sort:['newest','oldest','name','largest'].includes(source.sort || '') ? source.sort! : 'newest',
    };
}
export function readLibraryFilters(store=storage()): LibraryFilters {
    try {return cleanFilters(JSON.parse(store?.getItem(filterKey)||'{}'));} catch {return {...DEFAULT_FILTERS};}
}
export function saveLibraryFilters(value: LibraryFilters,store=storage()) {
    try {store?.setItem(filterKey,JSON.stringify(cleanFilters(value)));} catch { /* Local preferences are optional. */ }
}
export function readPreferredConsole(store=storage()): string {
    try {const id=store?.getItem(consoleKey)||'';return /^[a-f0-9]{12}$/i.test(id)?id.toLowerCase():'';} catch {return '';}
}
export function savePreferredConsole(id: string,store=storage()) {
    if(!/^[a-f0-9]{12}$/i.test(id))return;
    try {store?.setItem(consoleKey,id.toLowerCase());} catch { /* No permission decision is stored here. */ }
}
export function backupHost(backup: PS5Backup) {
    return backup.localOnly?'local':normal(backup.hostId)||normal(backup.host)||'unknown';
}
export function backupState(backup: PS5Backup): BackupState {
    if(backup.hasWorkspace||backup.hasImported)return 'editable';
    return backup.hasRawBackup?'unprepared':'missing';
}
export function matchesBackupHost(backup: PS5Backup,filters: Pick<LibraryFilters,'host'|'legacyHost'>) {
    return filters.host==='all' || backupHost(backup)===normal(filters.host) ||
        Boolean(filters.legacyHost && !backup.localOnly && !backup.hostId && backup.host===filters.legacyHost);
}
export function backupsForConsole(backups: PS5Backup[],console: PS5Console|null) {
    if(!console)return [];
    return backups.filter(b=>matchesBackupHost(b,{host:console.hostId,legacyHost:console.host}));
}
function created(backup: PS5Backup) {
    const time=Number(backup.createdAt)||0;
    return time>0&&time<1e12?time*1000:time;
}
export function filterBackups(backups: PS5Backup[],value: LibraryFilters,locale='zh-CN') {
    const choice=cleanFilters(value),tokens=normal(choice.query).split(/\s+/).filter(Boolean);
    const order=new Intl.Collator(locale,{numeric:true,sensitivity:'base'});
    return backups.filter(b=>{
        if(!matchesBackupHost(b,choice))return false;
        if(choice.owner!=='all'&&normal(b.owner)!==normal(choice.owner))return false;
        if(choice.platform!=='all'&&normal(b.platform||'ps5')!==choice.platform)return false;
        if(choice.state!=='all'&&backupState(b)!==choice.state)return false;
        const haystack=normal([b.id,b.timestamp,b.titleName,b.titleId,b.ownerName,b.owner,b.hostName,b.host,b.hostId,b.platform,
            ...(b.slots||[]).map(s=>[s.name,s.label,s.progress,s.image].join(' ')),...(b.decryptImages||[]).map(image=>image.name)].join(' '));
        return tokens.every(token=>haystack.includes(token));
    }).map((backup,index)=>({backup,index})).sort((a,b)=>{
        const by=choice.sort==='name'?order.compare(a.backup.titleName||a.backup.titleId,b.backup.titleName||b.backup.titleId)
            :choice.sort==='largest'?(b.backup.size||0)-(a.backup.size||0)
            :choice.sort==='oldest'?(created(a.backup)||Infinity)-(created(b.backup)||Infinity)
            :created(b.backup)-created(a.backup);
        return by||a.index-b.index;
    }).map(row=>row.backup);
}
export function hasLibraryFilters(filters: LibraryFilters) {
    return !!filters.query.trim()||filters.host!=='all'||filters.owner!=='all'||filters.platform!=='all'||filters.state!=='all';
}
export function deviceNextStep(value: {selected:boolean;checking:boolean;serviceReady:boolean;pairingChecking:boolean;pairingError?:boolean;paired:boolean;ready:boolean;active:boolean}) {
    if(value.active)return 'task';
    if(!value.selected)return 'console';
    if(value.checking)return 'checking';
    if(!value.serviceReady)return 'service';
    if(value.pairingChecking)return 'checking';
    if(value.pairingError&&!value.ready)return 'retry';
    return value.paired||value.ready?'browse':'pair';
}
