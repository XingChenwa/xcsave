import {uiText} from '../i18n';
type Source = {titleId?: string; encodings?: {[key: string]: string | undefined} | null};
type Target = {file: string; titleId?: string; encoding?: string; conversionFormat?: string};

const storyFile = (name: string) => /^(SARC[0-9]{4}|memory\.dat)$/i.test(name.replace(/\\/g, '/').split('/').pop() || '');
const known = (encoding?: string) => encoding === 'ASAV' || encoding === 'JSAV';

type Share = {titleId: string; files?: string[] | null};
const gtaVI = (title: string) => /^(PPSA01547|PPSA38500|PPSA29660)$/i.test(title);

// The catalog can only suggest compatibility. After download, show just
// the story files identified by the host. The host validates them again.
export function supportsPCShare(item: Share): boolean {
    return (gtaVI(item.titleId) || item.titleId === 'GTA6') && !!item.files?.some(storyFile);
}

export function pcShareFiles(source?: Share & Source): string[] {
    if (!source || !(gtaVI(source.titleId) || source.titleId === 'GTA6')) return [];
    return (source.files || []).filter(file => storyFile(file) && source.encodings?.[file] === 'JSAV');
}

export function canConvertReplacement(source: Source | undefined, file: string, target: Target | undefined, sameGame = false): boolean {
    return !!source && !!target && (!source.titleId || !target.titleId || source.titleId === target.titleId || sameGame) &&
        known(source.encodings?.[file]) && known(target.conversionFormat) && storyFile(file) && storyFile(target.file);
}

export function replacementEncodingProblem(source: Source | undefined, file: string, target: Target | undefined, convert = false): string {
    if (convert && canConvertReplacement(source, file, target)) return '';
    const required = target?.conversionFormat || target?.encoding;
    if (!source || !file || !required || source.encodings?.[file] === required) return '';
    return `${uiText("文件格式不兼容：")}${file}${uiText(" 是 ")}${source.encodings?.[file] || uiText('未识别格式')}${uiText("，目标 ")}${target!.file}${uiText(" 需要 ")}${required}${uiText("。直接替换不会转换格式，请勾选受支持的格式转换，或通过支持该游戏的模块导出兼容副本。")}`;
}

export function differentReplacementName(source: string, target: string): boolean {
    const leaf = (name: string) => name.replace(/\\/g, '/').split('/').pop()?.toLowerCase();
    return !!source && !!target && leaf(source) !== leaf(target);
}
