export type Mode='system'|'light'|'dark';
export type ThemeColors={accent:string;bg:string;surface:string;text:string;muted:string;border:string};
export type Theme={format:'xcsave-public-core-theme';version:1;name:string;mode:Mode;colors:Partial<ThemeColors>;texts:Partial<Record<'files'|'themes'|'settings'|'tagline',string>>;backgroundImage:string};
export const light:ThemeColors={accent:'#1367d6',bg:'#f1f5fb',surface:'#ffffff',text:'#142034',muted:'#52647d',border:'#dfe6f0'};
export const dark:ThemeColors={accent:'#54b7ff',bg:'#10151f',surface:'#181f2c',text:'#f2f6ff',muted:'#b6c4dc',border:'#344158'};
export const defaultTheme:Theme={format:'xcsave-public-core-theme',version:1,name:'xcsave',mode:'system',colors:{},texts:{},backgroundImage:''};
const keys=Object.keys(light) as (keyof ThemeColors)[];
const textKeys=['files','themes','settings','tagline'] as const;
function object(value:unknown):value is Record<string,unknown>{return !!value&&typeof value==='object'&&!Array.isArray(value);}
export function validBackground(value:string){
    if(value==='')return true;
    if(value.length>12*1024*1024)return false;
    const match=/^data:image\/(png|jpeg|webp);base64,([A-Za-z0-9+/]+={0,2})$/.exec(value);
    if(!match)return false;
    try{
        const bytes=atob(match[2].slice(0,32));
        return match[1]==='png'?bytes.startsWith('\x89PNG\r\n\x1a\n'):match[1]==='jpeg'?bytes.startsWith('\xff\xd8\xff'):bytes.startsWith('RIFF')&&bytes.slice(8,12)==='WEBP';
    }catch{return false;}
}
export function parseTheme(value:unknown):Theme{
    if(!object(value)||value.format!=='xcsave-public-core-theme'||value.version!==1)throw Error('Unsupported theme format');
    if(typeof value.name!=='string'||!value.name.trim()||value.name.length>80)throw Error('Invalid theme name');
    if(!['system','light','dark'].includes(String(value.mode)))throw Error('Invalid theme mode');
    const colors:Partial<ThemeColors>={},texts:Theme['texts']={};
    if(value.colors!==undefined){
        if(!object(value.colors)||Object.keys(value.colors).some(key=>!keys.includes(key as keyof ThemeColors)))throw Error('Unsupported color token');
        for(const key of keys)if(value.colors[key]!==undefined){
            const color=value.colors[key];if(typeof color!=='string'||!/^#[0-9a-f]{6}$/i.test(color))throw Error('Only hex colors are allowed');
            colors[key]=color;
        }
    }
    if(value.texts!==undefined){
        if(!object(value.texts)||Object.keys(value.texts).some(key=>!textKeys.includes(key as typeof textKeys[number])))throw Error('Unsupported text token');
        for(const key of textKeys)if(value.texts[key]!==undefined){
            const text=value.texts[key];if(typeof text!=='string'||text.length>80)throw Error('Invalid text override');
            texts[key]=text;
        }
    }
    const backgroundImage=value.backgroundImage??'';
    if(typeof backgroundImage!=='string'||!validBackground(backgroundImage))throw Error('Only local PNG, JPEG or WebP images are allowed');
    return {format:'xcsave-public-core-theme',version:1,name:value.name.trim(),mode:value.mode as Mode,colors,texts,backgroundImage};
}
export function resolveTheme(theme:Theme,systemDark:boolean):ThemeColors{
    return {...(theme.mode==='dark'||theme.mode==='system'&&systemDark?dark:light),...theme.colors};
}
export function readTheme(storage:Pick<Storage,'getItem'>):Theme{
    try{const text=storage.getItem('xcsave-public-core:theme');return text?parseTheme(JSON.parse(text)):{...defaultTheme,colors:{},texts:{}};}catch{return {...defaultTheme,colors:{},texts:{}};}
}
